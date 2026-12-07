# Runbook: despliegue a producción (ADR-025, ADR-030, ADR-031, ADR-022 y ADR-026)

Pasos manuales que hace León, en orden. Ningún agente ejecuta nada de esto (ADR-025, punto 14). Los comandos usan placeholders entre `<>`; ninguno lleva valores secretos. Los secretos se escriben siempre por la entrada estándar (`read -rs`), nunca en la línea de comandos, para que no queden en el historial de la shell. Ver también «Cómo cargar un secreto sin que se cuele otra cosa» en el paso 7.

Variables de entorno de cada app, con su propósito y origen: [docs/deploy/variables.md](../deploy/variables.md).

## Placeholders

| Placeholder | Qué es | De dónde sale |
|---|---|---|
| `<PROJECT_ID>` | Proyecto de GCP de la API | Lo eliges en el paso 1 (por ejemplo `huitzi-blog-prod`) |
| `<PROJECT_NUMBER>` | Número del proyecto | `gcloud projects describe <PROJECT_ID> --format='value(projectNumber)'` |
| `<BILLING_ACCOUNT_ID>` | Cuenta de facturación | `gcloud billing accounts list` |
| `<GITHUB_REPO_ID>` | Id numérico del repo en GitHub (no cambia si se renombra) | `gh api repos/HuitziDomingo/personal-blog --jq .id` (hoy `1441416732`) |
| `<GITHUB_OWNER_ID>` | Id numérico del dueño del repo en GitHub | `gh api users/HuitziDomingo --jq .id` (hoy `42973573`) |
| `<FILES_BUCKET>` | Bucket público de portadas y CV (`FILES_GCS_BUCKET`) | Lo eliges en el paso 8 (único en todo GCS) |
| `<BACKUP_BUCKET>` | Bucket privado de respaldos | Lo eliges en el paso 8 |
| `<ADMIN_EMAIL>` | Email del administrador inicial | Tuyo |

Región: `us-central1` en todo (ADR-025, punto 2: el mapeo de dominio solo existe en algunas regiones).

```sh
export PROJECT_ID=<PROJECT_ID>
export REGION=us-central1
gcloud config set project "$PROJECT_ID"
```

## 1. Proyecto y facturación

```sh
gcloud projects create "$PROJECT_ID" --name="personal-blog"
gcloud billing projects link "$PROJECT_ID" --billing-account=<BILLING_ACCOUNT_ID>
```

El proyecto de la API tiene facturación (Cloud Run la exige). La clave de Gemini se crea en **otro** proyecto, sin facturación (ADR-021 y ADR-025, punto 9).

## 2. APIs

```sh
gcloud services enable \
  run.googleapis.com \
  artifactregistry.googleapis.com \
  secretmanager.googleapis.com \
  iam.googleapis.com \
  iamcredentials.googleapis.com \
  sts.googleapis.com \
  storage.googleapis.com \
  monitoring.googleapis.com \
  billingbudgets.googleapis.com \
  cloudscheduler.googleapis.com
```

## 3. Presupuesto (unos 5 USD al mes)

Primero, para que el tope exista antes de gastar nada (ADR-025, punto 3). El presupuesto **solo avisa**; el tope real es `max-instances=1`.

El monto va en la **moneda de la cuenta de facturación**; otra moneda da error. Para ver cuál es:

```sh
gcloud billing accounts describe <BILLING_ACCOUNT_ID> --format='value(currencyCode)'
```

Con una cuenta en pesos mexicanos, 100 MXN son unos 5 USD. `--filter-projects` pide el **número** del proyecto, no su id:

```sh
gcloud billing budgets create \
  --billing-account=<BILLING_ACCOUNT_ID> \
  --display-name="personal-blog" \
  --budget-amount=100MXN \
  --filter-projects="projects/<PROJECT_NUMBER>" \
  --threshold-rule=percent=0.5 \
  --threshold-rule=percent=0.9 \
  --threshold-rule=percent=1.0
```

Los avisos llegan a los administradores de la cuenta de facturación por email.

## 4. Cuentas de servicio

Tres, cada una con lo mínimo (ADR-025, punto 7):

```sh
gcloud iam service-accounts create api-deploy  --display-name="Deploy de la API (GitHub Actions)"
gcloud iam service-accounts create api-runtime --display-name="Ejecución de la API (Cloud Run)"
gcloud iam service-accounts create mongo-backup --display-name="Respaldo de Mongo (Cloud Run Job)"

export DEPLOY_SA="api-deploy@$PROJECT_ID.iam.gserviceaccount.com"
export RUNTIME_SA="api-runtime@$PROJECT_ID.iam.gserviceaccount.com"
export BACKUP_SA="mongo-backup@$PROJECT_ID.iam.gserviceaccount.com"
```

| Cuenta | Roles | Dónde |
|---|---|---|
| `api-deploy` | `roles/run.developer` | Proyecto (crea y actualiza el servicio; no puede cambiar su IAM) |
| | `roles/artifactregistry.writer` | Solo el repositorio `api` (paso 6) |
| | `roles/iam.serviceAccountUser` | Solo sobre `api-runtime` y `mongo-backup` (para desplegar el servicio y el job con ellas) |
| `api-runtime` | `roles/secretmanager.secretAccessor` | Solo cada secreto que usa (paso 7) |
| | `roles/storage.objectUser` | Solo `<FILES_BUCKET>` (paso 8) |
| `mongo-backup` | `roles/secretmanager.secretAccessor` | Solo `mongo-uri` |
| | `roles/storage.objectCreator` | Solo `<BACKUP_BUCKET>`: crea respaldos, no puede leerlos ni borrarlos |
| | `roles/run.invoker` | Solo el job `mongo-backup` (paso 18): Cloud Scheduler lo ejecuta con esta cuenta |

`api-deploy` no tiene acceso a ningún secreto. `--set-secrets` solo guarda la referencia; quien lee el valor es `api-runtime` al arrancar.

```sh
gcloud projects add-iam-policy-binding "$PROJECT_ID" \
  --member="serviceAccount:$DEPLOY_SA" --role=roles/run.developer --condition=None

gcloud iam service-accounts add-iam-policy-binding "$RUNTIME_SA" \
  --member="serviceAccount:$DEPLOY_SA" --role=roles/iam.serviceAccountUser

gcloud iam service-accounts add-iam-policy-binding "$BACKUP_SA" \
  --member="serviceAccount:$DEPLOY_SA" --role=roles/iam.serviceAccountUser
```

Los demás bindings van en los pasos 6, 7 y 8, sobre cada recurso.

## 5. Workload Identity Federation

GitHub Actions cambia su token de OIDC por credenciales de corta duración. No hay llaves JSON.

```sh
gcloud iam workload-identity-pools create github \
  --location=global --display-name="GitHub Actions"

gcloud iam workload-identity-pools providers create-oidc personal-blog \
  --location=global \
  --workload-identity-pool=github \
  --display-name="personal-blog" \
  --issuer-uri="https://token.actions.githubusercontent.com" \
  --attribute-mapping="google.subject=assertion.sub,attribute.repository_id=assertion.repository_id,attribute.ref=assertion.ref" \
  --attribute-condition="assertion.repository_id=='<GITHUB_REPO_ID>' && assertion.ref=='refs/heads/main'"
```

La condición deja pasar solo tokens de este repo (por id, que no cambia aunque se renombre) y de `main`. La cuenta de despliegue, además, acepta un solo `subject`, el del environment `production` de GitHub. El respaldo ya no usa WIF: es un Cloud Run Job con su propia cuenta (ADR-030).

**El `subject` es inmutable.** Este repo usa el formato de *immutable subject* de GitHub: el `sub` del token lleva el id del dueño y el del repo además de sus nombres, `repo:<dueño>@<GITHUB_OWNER_ID>/<repo>@<GITHUB_REPO_ID>:environment:<environment>`, no `repo:HuitziDomingo/personal-blog:environment:production`. Con el formato viejo el binding no coincide y la autenticación del workflow falla. Para ver qué formato usa el repo:

```sh
gh api repos/HuitziDomingo/personal-blog/actions/oidc/customization/sub
```

La respuesta describe la plantilla del `sub` del repo. Con el formato inmutable, el `sub` del environment `production` es el de abajo; los dos ids salen de la tabla de placeholders.

```sh
export POOL="projects/<PROJECT_NUMBER>/locations/global/workloadIdentityPools/github"

gcloud iam service-accounts add-iam-policy-binding "$DEPLOY_SA" \
  --role=roles/iam.workloadIdentityUser \
  --member="principal://iam.googleapis.com/$POOL/subject/repo:HuitziDomingo@42973573/personal-blog@1441416732:environment:production"
```

Nombre completo del provider (va en la variable de GitHub `GCP_WIF_PROVIDER`):

```sh
gcloud iam workload-identity-pools providers describe personal-blog \
  --location=global --workload-identity-pool=github --format='value(name)'
```

## 6. Artifact Registry

```sh
gcloud artifacts repositories create api \
  --repository-format=docker --location="$REGION" \
  --description="Imágenes de la API"

gcloud artifacts repositories add-iam-policy-binding api \
  --location="$REGION" --member="serviceAccount:$DEPLOY_SA" --role=roles/artifactregistry.writer
```

Política de limpieza: conserva las 5 imágenes más recientes y borra las de más de 30 días que no estén entre ellas. Guárdala en un archivo fuera del repo, `cleanup.json`:

```json
[
  { "name": "keep-recent", "action": { "type": "Keep" }, "mostRecentVersions": { "keepCount": 5 } },
  { "name": "delete-old", "action": { "type": "Delete" }, "condition": { "olderThan": "30d" } }
]
```

```sh
gcloud artifacts repositories set-cleanup-policies api \
  --location="$REGION" --policy=cleanup.json --no-dry-run
```

## 7. Secret Manager

```sh
# JWT_SECRET: aleatorio, nunca pasa por la pantalla.
openssl rand -base64 48 | tr -d '\n' | gcloud secrets create jwt-secret --replication-policy=automatic --data-file=-

# URI de Mongo (del paso 9). Pégala cuando la pida; no se ve ni queda en el historial.
read -rs MONGO_URI && printf '%s' "$MONGO_URI" | gcloud secrets create mongo-uri --replication-policy=automatic --data-file=- ; unset MONGO_URI

# Clave de Gemini, creada en el proyecto SIN facturación (ADR-021).
read -rs GEMINI_API_KEY && printf '%s' "$GEMINI_API_KEY" | gcloud secrets create gemini-api-key --replication-policy=automatic --data-file=- ; unset GEMINI_API_KEY
```

**Cómo cargar un secreto sin que se cuele otra cosa:**

- **No copies el comando al portapapeles** para pegar después el secreto. Si en algún paso usas `pbpaste` (por ejemplo `pbpaste | gcloud secrets create …`), lee lo que esté en el portapapeles en ese momento, que puede ser el propio comando. El secreto queda guardado con un valor equivocado y sin que se vea.
- **Lo más seguro es la consola:** *Secret Manager → Crear secreto* (o *Nueva versión*), pegando el valor en el campo.
- **Si el valor está en tu `.env`,** léelo del archivo sin mostrarlo, quitando las comillas simples y dobles con que `.env` lo guarda (no sirve si el secreto contiene comillas):

  ```sh
  grep '^GEMINI_API_KEY=' .env | cut -d= -f2- | tr -d "'\"" | tr -d '\n' \
    | gcloud secrets create gemini-api-key --replication-policy=automatic --data-file=-
  ```

- Comprueba el largo sin ver el valor: `gcloud secrets versions access latest --secret=<secreto> | wc -c`.

Accesos, uno por secreto:

```sh
for s in jwt-secret mongo-uri gemini-api-key; do
  gcloud secrets add-iam-policy-binding "$s" --member="serviceAccount:$RUNTIME_SA" --role=roles/secretmanager.secretAccessor
done
gcloud secrets add-iam-policy-binding mongo-uri --member="serviceAccount:$BACKUP_SA" --role=roles/secretmanager.secretAccessor
```

**Token de Cloudflare (portadas, ADR-026):** solo cuando se encienda `IMAGES_ENABLED`. Se crea y se carga en el paso 21 (BLOG-114): secreto `cloudflare-ai-token`, acceso solo para `api-runtime`.

Para rotar un secreto: `gcloud secrets versions add <secreto> --data-file=-` y volver a desplegar (Cloud Run lee `latest` al arrancar cada instancia).

## 8. Buckets

**Archivos (portadas y CV):** una sola configuración `FILES_*` para los dos (decisión de León sobre #143 y #128). Lectura pública, como piden ADR-026 (punto 9) y ADR-028 (punto 6: el PDF se sirve desde el dominio del almacenamiento, no desde `huitzi.xyz`).

```sh
gcloud storage buckets create gs://<FILES_BUCKET> \
  --location="$REGION" --uniform-bucket-level-access

gcloud storage buckets add-iam-policy-binding gs://<FILES_BUCKET> \
  --member=allUsers --role=roles/storage.objectViewer
gcloud storage buckets add-iam-policy-binding gs://<FILES_BUCKET> \
  --member="serviceAccount:$RUNTIME_SA" --role=roles/storage.objectUser
```

La API lo usa con `FILES_STORE=gcs` (ya en `services/api/deploy/production.env.yaml`) y `FILES_GCS_BUCKET=<FILES_BUCKET>`, que el workflow agrega desde la variable de GitHub `FILES_GCS_BUCKET` (paso 10). Sin esa variable el workflow no despliega. `FILES_GCS_PUBLIC_URL` se deja sin definir: las URLs públicas salen de `https://storage.googleapis.com`. La API se autentica con la cuenta `api-runtime` de Cloud Run (Application Default Credentials), sin llaves.

> **Pendiente de decisión de León (ADR-028, punto 6):** GCS **no envía `X-Content-Type-Options: nosniff`** en los objetos públicos, y no hay forma de agregar esa cabecera desde los metadatos del objeto. El `Content-Type: application/pdf` sí se fija al subir y el archivo se sirve desde `storage.googleapis.com`, aislado de `huitzi.xyz` y `admin.huitzi.xyz`, que es la defensa principal. Opciones: aceptar el riesgo y corregir ADR-028 con un ADR nuevo, o servir los archivos a través de algo que sí ponga la cabecera (la propia API o un balanceador; este último cuesta unos $18 USD al mes, ADR-025). Compruébalo tras el primer PDF: `curl -sSI https://storage.googleapis.com/<FILES_BUCKET>/cv/<archivo>.pdf`.

`--pap` y `--no-pap` (prevención de acceso público) ya no reciben valor: `--public-access-prevention=enforced` o `=inherited` dan error. El bucket público se crea sin la bandera, y el de respaldos con `--pap`.

**Respaldos:** privado, con borrado a los 90 días (ADR-025, punto 5). Archivo `lifecycle.json` fuera del repo:

```json
{ "rule": [ { "action": { "type": "Delete" }, "condition": { "age": 90 } } ] }
```

```sh
gcloud storage buckets create gs://<BACKUP_BUCKET> \
  --location="$REGION" --uniform-bucket-level-access --pap
gcloud storage buckets update gs://<BACKUP_BUCKET> --lifecycle-file=lifecycle.json
gcloud storage buckets add-iam-policy-binding gs://<BACKUP_BUCKET> \
  --member="serviceAccount:$BACKUP_SA" --role=roles/storage.objectCreator
```

## 9. MongoDB Atlas M0

En la consola de Atlas (ADR-025, punto 4):

1. Crea un cluster **M0** en Google Cloud, región **Iowa (us-central1)**. Si M0 no se ofrece ahí, la región de Google Cloud más cercana que lo tenga.
2. **Database Access:**
   - `blog-api`: contraseña larga (generada por Atlas), rol `readWrite` **solo** sobre la base `personal_blog`.
   - `blog-mcp` (solo si algún día el MCP se conecta a producción, ADR-019): rol `read` solo sobre `personal_blog`.
3. **Network Access:** `0.0.0.0/0`. Riesgo aceptado en ADR-025: Cloud Run no tiene IP de salida fija gratuita. La defensa es la contraseña larga, el usuario con permisos mínimos y TLS (Atlas lo exige).
4. Copia la cadena de conexión `mongodb+srv://blog-api:<contraseña>@…/?retryWrites=true&w=majority` y guárdala con el paso 7 (`mongo-uri`). La contraseña va URL-encoded.

Los respaldos usan la misma URI; `readWrite` incluye la lectura que necesita `mongodump`.

## 10. Environments y variables de GitHub

**Settings → Environments:**

- `production`: *Required reviewers* = León; *Deployment branches* = solo `main`. Cada despliegue (de la API o del job de respaldo) espera tu aprobación.

Ya no hace falta el environment `backup` (ADR-030). Si lo creaste, bórralo.

**Settings → Secrets and variables → Actions → Variables** (no son secretas; nada va en *Secrets*):

| Variable | Valor |
|---|---|
| `GCP_PROJECT_ID` | `<PROJECT_ID>` |
| `GCP_WIF_PROVIDER` | El `name` del paso 5: `projects/<PROJECT_NUMBER>/locations/global/workloadIdentityPools/github/providers/personal-blog` |
| `GCP_DEPLOY_SA` | `api-deploy@<PROJECT_ID>.iam.gserviceaccount.com` |
| `GCP_RUNTIME_SA` | `api-runtime@<PROJECT_ID>.iam.gserviceaccount.com` |
| `GCP_BACKUP_SA` | `mongo-backup@<PROJECT_ID>.iam.gserviceaccount.com` |
| `FILES_GCS_BUCKET` | `<FILES_BUCKET>` |
| `GCP_ARTIFACT_REPO` | `api` |
| `GCP_BACKUP_BUCKET` | `<BACKUP_BUCKET>` |
| `CLOUD_RUN_SERVICE` | `api` |
| `GEMINI_MODEL` | Modelo del asistente, incluido en el plan gratuito |

## 11. Primer despliegue de la API

1. *Actions → deploy-api → Run workflow*, rama `main`, `target` = `api` (ADR-030: nunca se dispara solo). El job `check` comprueba que el `ci` de ese commit esté en verde.
2. Aprueba el job `deploy` (environment `production`). Al terminar corre `scripts/smoke.sh --read-only` contra el servicio.
3. El servicio nace privado. Ábrelo a internet una sola vez (la cuenta de despliegue no puede cambiar el IAM del servicio, a propósito):

   ```sh
   gcloud run services add-iam-policy-binding api --region="$REGION" \
     --member=allUsers --role=roles/run.invoker
   ```

4. **Administrador inicial** (solo la primera vez, con la colección `users` vacía):

   ```sh
   read -rs ADMIN_PASSWORD && printf '%s' "$ADMIN_PASSWORD" | gcloud secrets create initial-admin-password --data-file=- ; unset ADMIN_PASSWORD
   gcloud secrets add-iam-policy-binding initial-admin-password --member="serviceAccount:$RUNTIME_SA" --role=roles/secretmanager.secretAccessor
   gcloud run services update api --region="$REGION" \
     --update-env-vars=INITIAL_ADMIN_EMAIL=<ADMIN_EMAIL> \
     --update-secrets=INITIAL_ADMIN_PASSWORD=initial-admin-password:latest
   ```

   Entra al admin y comprueba la sesión. El siguiente despliegue del workflow quita las dos variables (reemplaza todas con `--env-vars-file` y `--set-secrets`). Después borra el secreto: `gcloud secrets delete initial-admin-password`.

### Runs olvidados esperando aprobación (BLOG-186)

Un run de `deploy-api` que espera la aprobación de `production` ya no bloquea a los siguientes:

* **Cancelación automática.** Cuando un run nuevo pasa su `check`, el job `supersede` cancela los runs anteriores **del mismo target** que siguen en «Waiting». Antes de cancelar cada uno, vuelve a comprobar que el run y su job `deploy` sigan esperando: nunca cancela uno ya aprobado.
* **Cada target por su lado.** Un run de `backup-job` en espera no se toca al lanzar `api`, ni al revés.
* **Despliegues aprobados.** El job `deploy` tiene un grupo de concurrencia por target (`deploy-api-api`, `deploy-api-backup-job`): si apruebas dos, el segundo espera a que termine el primero.

Para revisarlo o hacerlo a mano:

```sh
# Runs que esperan aprobación (el título dice el target: "deploy-api api" o "deploy-api backup-job")
gh run list --workflow deploy-api.yml --status waiting --json databaseId,displayTitle,headSha,createdAt

# Antes de cancelar uno, confirma que su job deploy sigue en "waiting"
gh run view <RUN_ID> --json status,jobs --jq '{status, jobs: [.jobs[] | {name, status}]}'
gh run cancel <RUN_ID>
```

Los runs anteriores a BLOG-186 se titulan solo «deploy-api», así que `supersede` no los reconoce: si queda alguno en espera, cancélalo a mano. Además, GitHub cancela por su cuenta un run que lleva 30 días esperando aprobación.

## 12. Migración del contenido local (BLOG-159)

Copia los posts de tu Mongo local a Atlas y sus portadas de `services/api/tmp/files/` al bucket, con las URLs reescritas de `http://localhost:8080/media/...` a `https://storage.googleapis.com/<FILES_BUCKET>/...` (portada, imagen de Open Graph e imágenes del markdown; el `blurDataUrl` es un `data:` y se copia tal cual). Lo corres tú, desde la raíz del repo, con tu sesión de `gcloud`. Solo copia la colección `posts`: ni usuarios, ni sesiones, ni comentarios, ni CV, ni el índice del RAG.

1. Mongo local arriba y el proyecto correcto en `gcloud`:

   ```sh
   make db-up
   gcloud config get-value project   # debe ser <PROJECT_ID>
   ```

2. **Simulacro** (es el modo por defecto). La URI sale de Secret Manager dentro de `$(...)`: no pasa por la pantalla ni queda en el historial, y el comando nunca la imprime.

   ```sh
   TARGET_MONGO_URI="$(gcloud secrets versions access latest --secret=mongo-uri)" \
     make prod-migrate-content TARGET_DB=personal_blog TARGET_BUCKET=<FILES_BUCKET>
   ```

   Revisa lo que informa: cuántos posts se migran y cuáles se excluyen, qué hará con cada uno (`crear`, `actualizar`, `sin cambios`, `no se pisa` si se editó en Atlas después que en local, `conflicto`), qué URLs reescribe, qué archivos sube con qué `Content-Type`, y los problemas. Con cualquier problema (una portada que falta en disco, un slug que en Atlas tiene otro `_id`, una URL local que no sabe reescribir) sale con error y no escribe nada.

   Por defecto migra los estados `published` y `draft`; los `archived` (por ejemplo, los posts que dejan los flujos de Bruno) quedan fuera. Para elegir posts, `SLUGS=slug-1,slug-2`; para otros estados, `STATUSES=published`. Tu base local tiene posts de prueba (`prueba-isr-…`): usa `SLUGS` con los reales.

3. **Escritura**, con los mismos argumentos y `DRY_RUN=0`:

   ```sh
   TARGET_MONGO_URI="$(gcloud secrets versions access latest --secret=mongo-uri)" \
     make prod-migrate-content TARGET_DB=personal_blog TARGET_BUCKET=<FILES_BUCKET> DRY_RUN=0
   ```

   Sube primero los archivos (`gcloud storage cp --no-clobber`, con el `Content-Type`, `Cache-Control` y `Content-Disposition` con que los sube la API) y después escribe los posts por su `_id`, con sus fechas y su estado. Es idempotente: puedes volver a correrlo; no duplica posts ni vuelve a subir un archivo que ya está.

4. **Comprobación:**

   ```sh
   API_URL="$(gcloud run services describe api --region="$REGION" --format='value(status.url)')"
   curl -sS "$API_URL/api/v1/posts" | jq -r '.items[].slug'
   gcloud storage ls -L "gs://<FILES_BUCKET>/covers/**" | grep -E "^gs://|Content-Type|Cache-Control"
   ```

Después:

- **Portadas en la web:** solo se ven con `COVER_IMAGES_BASE_URL=https://storage.googleapis.com/<FILES_BUCKET>/covers/` en Vercel (paso 15 y [variables](../deploy/variables.md)).
- **RAG:** si `RAG_ENABLED=true`, entra al admin y usa *Ajustes → Reindexar todo*: el índice no se copia.
- **Autor:** `author_id` es el id de tu administrador local, que no existe en Atlas. Ninguna regla de la API depende de él; solo se devuelve en las respuestas.
- **Portadas de los posts de la web anterior** (`arreglos` y `backend-api`, BLOG-076): si en local apuntan a `http://localhost:3000/img/blog/...`, el comando lo reporta como problema. Excluye esos slugs con `SLUGS` y asígnales la portada en producción con `make api-migrate-covers` y `SITE_URL=https://huitzi.xyz` (ver `docs/development.md`, «Portadas de los posts migrados»).
- **Imágenes en línea de los posts de la web anterior** (`backend-api`, BLOG-181): apuntan a `/img/blog/...`, que solo sirve `huitzi.xyz`; en la vista previa del admin se ven rotas. Pásalas al bucket (primero el simulacro, que no escribe nada):

  ```sh
  MIGRATE_MONGO_URI="$(gcloud secrets versions access latest --secret=mongo-uri)" \
    make api-migrate-inline-images MIGRATE_DB=personal_blog BUCKET=<FILES_BUCKET>
  MIGRATE_MONGO_URI="$(gcloud secrets versions access latest --secret=mongo-uri)" \
    make api-migrate-inline-images MIGRATE_DB=personal_blog BUCKET=<FILES_BUCKET> DRY_RUN=0
  ```

  Debe decir «4 URLs reescritas» en `backend-api`. Comprueba: `curl -sS https://api.huitzi.xyz/api/v1/posts/backend-api | grep -o 'storage.googleapis.com[^)]*' | head`, cada URL con `curl -sSI` (200, `image/webp`), la vista previa del admin y, en un minuto, `huitzi.xyz/blog/backend-api`.
- **Revertir:** si Atlas ya tenía posts, respáldalo antes (paso 18 o `mongodump`). Un post migrado por error se borra desde el admin.

## 13. Verificación del dominio

```sh
gcloud domains verify huitzi.xyz
```

Abre Search Console y agrega `huitzi.xyz` como propiedad de tipo **Dominio**, no **Prefijo de URL**: el mapeo de Cloud Run pide la verificación del dominio entero, y la de prefijo no cuenta. Crea en Vercel el registro `TXT` que te da (paso 16). Usa la misma cuenta de Google con la que corres `gcloud`.

## 14. Mapeo de dominio de Cloud Run

Gratuito, en vista previa (ADR-025, punto 2):

```sh
gcloud beta run domain-mappings create --service=api --domain=api.huitzi.xyz --region="$REGION"
gcloud beta run domain-mappings describe --domain=api.huitzi.xyz --region="$REGION"
```

`describe` muestra el registro DNS a crear (normalmente `CNAME api → ghs.googlehosted.com.`). El certificado se emite solo cuando el DNS resuelve; puede tardar hasta 24 h.

## 15. Vercel

Dos proyectos, plan Hobby, importados del mismo repo (ADR-025, punto 6):

| | Web | Admin |
|---|---|---|
| Root Directory | `apps/web` | `apps/admin` |
| Framework | Next.js | Other |
| Install Command | por defecto (pnpm, por `packageManager`) | por defecto |
| Build Command | por defecto (`next build`) | `pnpm build` (corre los chequeos de URL y CSP; nunca `ng build` directo) |
| Output Directory | por defecto | `dist/admin/browser` |
| Node.js | 24.x | 24.x |
| Production Branch | `main` | `main` |
| Dominio | `huitzi.xyz` (y `www` con redirección) | `admin.huitzi.xyz` |
| Variables (Production) | ver [docs/deploy/variables.md](../deploy/variables.md#web-vercel-proyecto-appsweb) | ninguna: la URL de la API está en `angular.json` |

**Ignored Build Step: `Automatic`.** En cada proyecto, *Settings → Git → Ignored Build Step* queda en **Automatic** (el comportamiento por defecto de Vercel): se construyen producción y previews.

> **No uses el comando `[ "$VERCEL_ENV" != "production" ]`.** Este paso lo recomendaba para no construir previews (Vercel salta el build cuando el comando sale con 0). En la práctica canceló **todos** los builds de producción desde el 25 de noviembre de 2026: ningún merge a `main` llegaba a `huitzi.xyz`. León lo cambió a *Automatic* el 1 de diciembre.

**Previews contra la API de producción (ADR-025, punto 6).** No hay API de staging: una preview es un build más de la misma app, que lee la API de producción.

- **Web:** necesita `API_BASE_URL` también en el entorno *Preview* (sin ella el build falla) y lee solo los endpoints públicos (posts, comentarios aprobados, CV). El envío de comentarios desde una preview no funciona: su origen no está en `ALLOWED_ORIGINS`.
- **Admin:** tiene `https://api.huitzi.xyz` fijo en el build y en su CSP, pero **no puede iniciar sesión contra producción**: el origen `*.vercel.app` no está en `ALLOWED_ORIGINS` (la API responde 403 al login por `Origin`) y las cookies `SameSite=Strict` no viajan entre sitios. Es a propósito: no agregues previews a `ALLOWED_ORIGINS`.
- Las previews tienen la protección de despliegues de Vercel: se abren con tu sesión de Vercel.

Ningún secreto va en Vercel (ADR-025, punto 8): solo la URL pública de la API.

## 16. DNS en Vercel

Los nameservers de `huitzi.xyz` son los de Vercel, así que su DNS se administra en Vercel, no en DreamHost (DreamHost sigue siendo solo el registrador; [ADR-031](../adr/031-dns-de-huitzi-xyz-en-vercel.md)). En *Vercel → Domains → `huitzi.xyz` → DNS Records*, con los valores exactos que te muestren Search Console y Cloud Run:

| Nombre | Tipo | Valor | Para |
|---|---|---|---|
| `@` (`huitzi.xyz`) | `TXT` | `google-site-verification=…` (paso 13) | Verificación del dominio |
| `api` | `CNAME` | `ghs.googlehosted.com.` (el de `describe`, paso 14) | API |

La web (`huitzi.xyz` y `www`) y el admin (`admin.huitzi.xyz`) no necesitan registros a mano: Vercel los crea al asignar el dominio a cada proyecto (paso 15). Comprueba con `dig +short api.huitzi.xyz`, `dig +short admin.huitzi.xyz` y `dig +short TXT huitzi.xyz`.

## 17. Uptime check

```sh
gcloud monitoring uptime create api-health \
  --resource-type=uptime-url \
  --resource-labels=host=api.huitzi.xyz,project_id="$PROJECT_ID" \
  --protocol=https --path=/health --period=15
```

Con `min-instances=0`, cada chequeo puede despertar una instancia. Con 15 minutos el costo sigue en el nivel gratuito; no lo bajes de 5.

Crea una alerta sobre ese chequeo en *Monitoring → Alerting* con notificación por email.

## 18. Respaldo (Cloud Run Job, ADR-030)

1. *Actions → deploy-api → Run workflow*, rama `main`, `target` = `backup-job`, y aprueba el job. Crea o actualiza el Cloud Run Job `mongo-backup` (imagen de `services/api/deploy/backup/`); no lo ejecuta.
2. Programación semanal (domingos 09:00 UTC), una sola vez:

   ```sh
   PROJECT_ID="$PROJECT_ID" sh services/api/deploy/backup/scheduler.sh
   ```

3. Primera ejecución a mano y comprobación:

   ```sh
   gcloud run jobs execute mongo-backup --region="$REGION" --wait
   gcloud storage ls -l gs://<BACKUP_BUCKET>/
   ```

4. Prueba restaurarlo en tu Mongo local una vez (ver **Reversión → Base de datos**).

El historial de ejecuciones queda en *Cloud Run → Jobs → mongo-backup*; agrega una alerta de log en *Monitoring → Alerting* para las ejecuciones fallidas.

## 19. Verificación del primer despliegue (BLOG-041)

1. **Salud:** `curl -sS https://api.huitzi.xyz/health`.
2. **IP del cliente y `TRUSTED_PROXIES`:** con `TRUSTED_PROXIES` vacía, la API usa la IP del socket, que en Cloud Run es la de su par interno, no la tuya. Haz unas peticiones y revisa en Cloud Logging el campo `remoteIp` del log de acceso (`accesslog.go`; va truncado a /24 en IPv4 y /48 en IPv6, para no guardar datos personales, pero alcanza para ver de qué red llega). La API escribe sus logs a **stderr**, así que su log en Cloud Logging es `run.googleapis.com%2Fstderr`; el de `stdout` está vacío y el de `requests` es el de Cloud Run, que muestra tu IP real:

   ```sh
   for i in 1 2 3; do curl -sS -o /dev/null https://api.huitzi.xyz/health; done
   gcloud logging read \
     "resource.type=\"cloud_run_revision\" AND resource.labels.service_name=\"api\" AND logName=\"projects/$PROJECT_ID/logs/run.googleapis.com%2Fstderr\" AND httpRequest.requestUrl=\"/health\"" \
     --freshness=10m --limit=5 --format='value(httpRequest.remoteIp)'
   ```

   Medido en producción (BLOG-041): `169.254.169.0` en todas las peticiones, así que el rango es `169.254.0.0/16` (paso 20).

   - si todas salen con la misma IP interna, el rate limit por IP está agrupando a todos los clientes;
   - decide el rango de confianza según lo que veas (por ejemplo, el de los frontends de Google) y ponlo en `TRUSTED_PROXIES` en `services/api/deploy/production.env.yaml`, en un PR. No confíes en `X-Forwarded-For` sin ese rango: cualquiera podría falsificar su IP.
3. **Cookies:** inicia sesión en `https://admin.huitzi.xyz` y revisa en DevTools que `access_token` y `refresh_token` lleguen con `Secure`, `HttpOnly`, `SameSite=Strict` y el dominio y path esperados (ADR-005).
4. **Cache-Control:** `curl -sSI https://api.huitzi.xyz/api/v1/posts` (pública) y `/api/v1/auth/me` o `/api/v1/admin/posts` con sesión (DevTools): las privadas deben llevar `no-store` y Cloud Run no debe agregar ni quitar cabeceras de caché.
5. **CORS:** desde la consola de `https://huitzi.xyz`, una petición a la API funciona; desde otro origen, no.
6. **Web y admin:** las cabeceras de seguridad (`curl -sSI https://huitzi.xyz`, `https://admin.huitzi.xyz`) coinciden con `apps/web/lib/security-headers.ts` y `apps/admin/vercel.json`.

## 20. Encender los comentarios (ADR-022, BLOG-166)

Los comentarios se encienden en dos sitios: la API (el envío) y la web (el formulario, la lista y la CSP). Siempre en este orden: primero la API y después la web. Al revés, el formulario aparece y cada envío responde 404 («Los comentarios no están disponibles ahora»).

**Antes de empezar:** el rate limit de comentarios (3 cada 10 minutos por IP) solo sirve si la API ve la IP real del lector. Con `TRUSTED_PROXIES` vacía, detrás de Cloud Run todos los lectores comparten la IP del proxy: el tercer comentario del día de cualquiera bloquea a todos durante 10 minutos, y la API lo avisa al arrancar (`COMMENTS_ENABLED is true without TRUSTED_PROXIES`). Por eso el paso 1 es el punto 2 del paso 19.

1. **Mide la IP que ve la API.** Haz unas peticiones y lee el `remoteIp` que registró la API (el log de la app, que va a `stderr`: `run.googleapis.com%2Fstderr`; no el log de peticiones de Cloud Run, `run.googleapis.com%2Frequests`, que sí muestra tu IP):

   ```sh
   for i in 1 2 3; do curl -sS -o /dev/null https://api.huitzi.xyz/health; done
   gcloud logging read \
     "resource.type=\"cloud_run_revision\" AND resource.labels.service_name=\"api\" AND logName=\"projects/$PROJECT_ID/logs/run.googleapis.com%2Fstderr\" AND httpRequest.requestUrl=\"/health\"" \
     --freshness=10m --limit=5 --format='value(httpRequest.remoteIp)'
   ```

   - Si sale una dirección de `169.254.x.0` (el par interno de Cloud Run) en todas, el rango de confianza es `169.254.0.0/16`. Es una red de enlace local: nadie de internet puede conectarse desde ahí.
   - Si sale otra red interna, usa su rango. Si ya sale tu propia IP (truncada a /24), `X-Forwarded-For` no hace falta: deja `TRUSTED_PROXIES` vacía y anótalo en BLOG-041.
   - No pongas nunca un rango público ni `0.0.0.0/0` (la API no arranca con él): cualquiera podría elegir su IP con `X-Forwarded-For`.

2. **PR con la configuración** en `services/api/deploy/production.env.yaml` (el workflow reemplaza todas las variables con este archivo; un `gcloud run services update` suelto se pierde en el siguiente despliegue):

   ```yaml
   TRUSTED_PROXIES: "169.254.0.0/16"   # el rango del punto 1
   COMMENTS_ENABLED: "true"
   COMMENTS_MODERATION_ENABLED: "false" # "true" solo después de make api-moderation-samples
   ```

   `ALLOWED_ORIGINS` ya incluye `https://huitzi.xyz`, que es desde donde el navegador envía los comentarios. La moderación con Gemini es opcional y usa el secreto `gemini-api-key`, que el workflow ya monta: sin ella, los comentarios llegan a la cola «Sin análisis» y tú decides igual.

3. **Despliega la API:** con el PR mergeado y el `ci` de `main` en verde, *Actions → deploy-api → Run workflow*, rama `main`, `target` = `api`, y aprueba el job `deploy`. Tarda unos 4 minutos.

4. **Comprueba la API** (desde tu máquina; no crea datos, el slug no existe):

   ```sh
   # La IP que ve ahora la API: la tuya, truncada a /24.
   curl -sS -o /dev/null https://api.huitzi.xyz/health
   gcloud logging read \
     "resource.type=\"cloud_run_revision\" AND resource.labels.service_name=\"api\" AND logName=\"projects/$PROJECT_ID/logs/run.googleapis.com%2Fstderr\" AND httpRequest.requestUrl=\"/health\"" \
     --freshness=5m --limit=1 --format='value(httpRequest.remoteIp)'

   # Límite por IP: 404, 404, 404 y 429, aunque cada envío finja otra IP.
   for ip in 1.1.1.1 2.2.2.2 3.3.3.3 4.4.4.4; do
     curl -sS -o /dev/null -w '%{http_code}\n' -X POST -H "X-Forwarded-For: $ip" \
       -H 'Content-Type: application/json' -d '{"name":"prueba","content":"prueba"}' \
       https://api.huitzi.xyz/api/v1/posts/no-existe-blog-166/comments
   done

   # CORS desde la web: 204 con Access-Control-Allow-Origin: https://huitzi.xyz.
   curl -sS -o /dev/null -D - -X OPTIONS -H 'Origin: https://huitzi.xyz' \
     -H 'Access-Control-Request-Method: POST' -H 'Access-Control-Request-Headers: content-type' \
     https://api.huitzi.xyz/api/v1/posts/no-existe-blog-166/comments | grep -i '^HTTP\|access-control-allow-origin'
   ```

   Un 429 en el primer envío quiere decir que otra persona ya gastó el cupo de tu misma IP pública: espera 10 minutos y repite. Si los cuatro dan 404, el límite no está agrupando por IP real: vuelve al punto 1.

5. **Web en Vercel:** proyecto de `apps/web` → *Settings → Environment Variables* → `COMMENTS_ENABLED` = `true`, solo *Production* → *Save*. Guardar no cambia el sitio: Vercel aplica las variables solo a despliegues nuevos, y `next.config.ts` la lee en el build para la CSP (`connect-src 'self' https://api.huitzi.xyz`). Así que: *Deployments* → el despliegue de producción actual → *⋯* → *Redeploy* (la caché de build puede quedarse). No es una variable `NEXT_PUBLIC_*`: no llega al navegador. Tarda lo que un build, unos 2 a 4 minutos.

6. **Comprueba la web:**

   ```sh
   curl -sSI https://huitzi.xyz/blog/<un-slug> | grep -i '^content-security-policy'   # incluye connect-src 'self' https://api.huitzi.xyz
   ```

   Abre un post, envía un comentario de prueba: debe decir «Tu comentario está en revisión». En el admin, *Comentarios → Pendientes*, apruébalo. La página del post se regenera con ISR (60 s): pasado el minuto, la primera visita recibe la página vieja (`x-vercel-cache: STALE`) y dispara la regeneración; la siguiente ya lo muestra (`HIT`). Medido en el peor caso, aprobando justo después de una regeneración: 71 s, con recargas cada 10 s (BLOG-179).

   ```sh
   # Repite pasado un minuto: STALE y después HIT, con «Comentarios (N)» actualizado.
   curl -sS -D - -o /tmp/post.html https://huitzi.xyz/blog/<un-slug> | grep -i '^x-vercel-cache\|^age'
   perl -0ne 'print "Comentarios ($1)\n" if /Comentarios<!-- --> <span[^>]*>\(<!-- -->(\d+)/' /tmp/post.html
   ```

   Si sigue en `STALE` con un `age` que crece más allá de unos minutos, la regeneración está fallando: busca el error en *Vercel → Logs* filtrando por la ruta del post y reprodúcelo con `make web-build` y `make web-runtime-check`.

   Después recházalo (desaparece en el mismo tiempo) y queda en *Rechazados*, que se borran solos a los 30 días.

### Apagar los comentarios (spam o abuso)

El interruptor es la API: con `COMMENTS_ENABLED=false` el envío responde 404 para todos, incluidos los bots que no pasan por la web. Lo ya aprobado sigue visible y la cola del admin sigue funcionando.

1. **API, en 1 a 2 minutos** (crea una revisión nueva con el mismo contenedor; no reconstruye):

   ```sh
   gcloud run services update api --region="$REGION" --update-env-vars=COMMENTS_ENABLED=false
   ```

   El formulario sigue en la web, pero cada envío dice «Los comentarios no están disponibles ahora».
2. **El mismo día, un PR** con `COMMENTS_ENABLED: "false"` en `services/api/deploy/production.env.yaml`: el siguiente `deploy-api` reaplica el archivo y, si sigue en `"true"`, los vuelve a encender.
3. **Web (opcional, para quitar el formulario):** *Settings → Environment Variables* → `COMMENTS_ENABLED` = `false` → *Redeploy* (2 a 4 minutos). Más rápido: *Deployments* → el despliegue anterior a encenderlos → *Instant Rollback* (segundos), sabiendo que Vercel deja de promover despliegues nuevos hasta que lo deshagas.
4. **Limpia:** en el admin, rechaza lo pendiente y, en *Aprobados*, lo que se haya colado; desaparece del post en un minuto (ISR). No hay borrado manual: los rechazados se borran a los 30 días.

Si el spam viene de pocas IPs y quieres dejar los comentarios abiertos, baja el cupo en vez de apagarlos: `--update-env-vars=COMMENTS_RATE_LIMIT_MAX=1,COMMENTS_RATE_LIMIT_WINDOW_MINUTES=60` (y el mismo cambio en el archivo).

## 21. Encender las portadas generadas con IA (ADR-026, BLOG-114)

La API genera la portada con FLUX.1 [schnell] en Cloudflare Workers AI y el admin la ofrece en la sección «Portada» del editor solo si `GET /api/v1/admin/covers/status` responde `enabled: true` (BLOG-113). Hasta este paso todo está apagado (`IMAGES_ENABLED: "false"` en `services/api/deploy/production.env.yaml`) y el admin no ofrece generar.

**Antes de empezar (ADR-026, punto 11):** lee los términos de Black Forest Labs enlazados por Cloudflare, su Usage Policy y la documentación de uso de datos de Workers AI, y pide la exclusión de entrenamiento a `legal@blackforestlabs.ai`. Si los términos restringen el uso comercial de las salidas, no sigas: las portadas se quedan apagadas y se decide de nuevo con un ADR.

Requisitos que ya deberían estar: el asistente encendido (`ASSISTANT_ENABLED: "true"`, propone el tema; sin él la API no arranca con las portadas encendidas), el bucket `<FILES_BUCKET>` del paso 8 con `FILES_STORE: "gcs"` y `COVER_IMAGES_BASE_URL` en Vercel (paso 15) para que la web las muestre.

### 21.1. Cuenta de Cloudflare en el plan Workers Free

1. Crea la cuenta (o usa la tuya) y quédate en el plan **Workers Free**: incluye 10 000 neuronas diarias de Workers AI (se reinician a las 00:00 UTC) y, al pasarlas, las llamadas fallan con error en vez de cobrar. **No** pases a Workers Paid: rompería la regla de $0 de ADR-026. La API responde entonces 503 `image generation quota exhausted, try again tomorrow`.
2. **Account ID:** *Dashboard → Workers AI → Use REST API → Get Account ID*. Son 32 caracteres hexadecimales en minúscula. No es secreto (lo dice `docs/deploy/variables.md`): va en el archivo de variables, no en Secret Manager.

### 21.2. Token limitado a Workers AI

La [guía oficial de la API REST de Workers AI](https://developers.cloudflare.com/workers-ai/get-started/rest-api/) pide un token con **`Workers AI - Read` y `Workers AI - Edit`** (la inferencia es un `POST` a `/accounts/<ACCOUNT_ID>/ai/run/...`). Créalo a mano para controlar cada campo, en vez de con el botón de plantilla:

1. *My Profile → API Tokens → Create Token → Create Custom Token*. (Si prefieres que el token pertenezca a la cuenta y no a tu usuario: *Manage Account → Account API Tokens*; sirve igual.)
2. **Token name:** `personal-blog-api-workers-ai`.
3. **Permissions:** exactamente dos filas, las dos de tipo *Account*:
   - `Account` · `Workers AI` · `Read`
   - `Account` · `Workers AI` · `Edit`

   Ningún otro permiso: ni Workers Scripts, ni R2, ni Zone, ni DNS, ni nada de *User*.
4. **Account Resources:** `Include` · tu cuenta (la del Account ID). Nunca `All accounts`.
5. **Client IP Address Filtering:** déjalo vacío. Cloud Run no tiene una IP de salida fija gratuita (ADR-025), así que un filtro por IP dejaría la API sin portadas.
6. **TTL:** pon fecha de fin, por ejemplo a 12 meses, y apunta en tu calendario rotarlo una semana antes (ver «Rotar el token» abajo). Al vencer, la vista previa responde 503 `image generation is unavailable, try again later` y nada más se rompe.
7. *Continue to summary* → revisa que el resumen diga solo `Workers AI: Read, Edit` sobre tu cuenta → *Create Token*. **El valor solo se muestra una vez:** no lo copies a ningún archivo; pásalo directo al punto 21.3.

Comprueba el token sin gastar cuota (este endpoint no corre ningún modelo). Escríbelo cuando lo pida; no se ve ni queda en el historial:

```sh
read -rs CF_TOKEN && curl -sS -H "Authorization: Bearer $CF_TOKEN" \
  https://api.cloudflare.com/client/v4/user/tokens/verify | grep -o '"status":"[a-z]*"' ; unset CF_TOKEN
# "status":"active". Para un token de cuenta (Account API Tokens), la ruta es
# /client/v4/accounts/<ACCOUNT_ID>/tokens/verify.
```

### 21.3. Secret Manager

Mismo patrón que el paso 7: el valor se escribe por la entrada estándar y nunca pasa por la línea de comandos.

```sh
read -rs CLOUDFLARE_AI_TOKEN && printf '%s' "$CLOUDFLARE_AI_TOKEN" \
  | gcloud secrets create cloudflare-ai-token --replication-policy=automatic --data-file=- ; unset CLOUDFLARE_AI_TOKEN

# Largo sin ver el valor: debe coincidir con el del token (hoy suelen ser 40), sin salto de línea.
gcloud secrets versions access latest --secret=cloudflare-ai-token | wc -c

# Solo la cuenta de ejecución de la API lo puede leer; ni api-deploy ni mongo-backup.
gcloud secrets add-iam-policy-binding cloudflare-ai-token \
  --member="serviceAccount:$RUNTIME_SA" --role=roles/secretmanager.secretAccessor
```

### 21.4. PR que enciende las portadas

Un solo PR (`[ALTO]`), porque `deploy-api.yml` reemplaza **todas** las variables (`--env-vars-file`) y **todos** los secretos (`--set-secrets`) en cada despliegue: lo que no esté en el repo desaparece.

1. `services/api/deploy/production.env.yaml`:

   ```yaml
   IMAGES_ENABLED: "true"
   CLOUDFLARE_ACCOUNT_ID: "<ACCOUNT_ID>"
   # Opcionales; estos son los valores por defecto:
   # IMAGES_TIMEOUT_SECONDS: "30"
   # RATE_LIMIT_IMAGES_PER_MINUTE: "2"
   # RATE_LIMIT_IMAGES_PER_DAY: "20"
   ```

2. `.github/workflows/deploy-api.yml`, paso *Deploy the API to Cloud Run*: agrega el secreto a la lista de `--set-secrets`:

   ```sh
   --set-secrets "JWT_SECRET=jwt-secret:latest,MONGO_URI=mongo-uri:latest,GEMINI_API_KEY=gemini-api-key:latest,CLOUDFLARE_AI_TOKEN=cloudflare-ai-token:latest" \
   ```

   Si el secreto no existe o `api-runtime` no puede leerlo, el despliegue falla y la revisión anterior sigue sirviendo.
3. En la descripción del PR, el resultado de la imagen de prueba que pide ADR-029 (punto 5): formato, resolución y si trae C2PA o marcas de IA. Lo da `make api-cover-sample` en tu máquina, con el token en tu `.env` local (gasta **una** imagen de la cuota).

### 21.5. Desplegar y verificar sin gastar cuota

1. Con el PR mergeado y el `ci` de `main` en verde: *Actions → deploy-api → Run workflow*, rama `main`, `target` = `api`, y aprueba el job `deploy`.
2. **Arranque:** la API escribe una línea `cover generation enabled` con el modelo y el almacén. Si falta `CLOUDFLARE_ACCOUNT_ID`, el token o el asistente, no arranca y el log lo dice (`IMAGES_ENABLED is true but ...`).

   ```sh
   gcloud logging read \
     "resource.type=\"cloud_run_revision\" AND resource.labels.service_name=\"api\" AND jsonPayload.message=\"cover generation enabled\"" \
     --freshness=15m --limit=1 --format='value(jsonPayload.model,jsonPayload.store)'
   ```

3. **Estado, sin llamar a Cloudflare:** en `https://admin.huitzi.xyz`, abre un post. La sección «Portada» debe decir «Se genera con IA a partir del post guardado» y mostrar «Generar portada». (Es `GET /api/v1/admin/covers/status` → `{"enabled":true}`; con la sesión en DevTools → *Network*.)
4. **Una sola imagen real:** en un borrador de prueba, «Generar portada» (puede tardar hasta un minuto: Gemini y después Cloudflare). Revisa la vista previa, corrige el texto alternativo si hace falta y **Descartar** (no guarda nada) o **Aceptar portada** (sube a `gs://<FILES_BUCKET>/covers/<post>/...` y la asigna). Cada imagen de 4 pasos cuesta del orden de decenas a pocos cientos de neuronas de las 10 000 diarias, y el límite por usuario es de 2 por minuto y 20 por día.
5. **Log de la llamada** (nunca incluye el prompt): `result=ok`, la latencia y el tamaño.

   ```sh
   gcloud logging read \
     "resource.type=\"cloud_run_revision\" AND resource.labels.service_name=\"api\" AND jsonPayload.message=\"image generator call\"" \
     --freshness=15m --limit=3 --format='value(jsonPayload.result,jsonPayload.latency_ms,jsonPayload.cover_bytes)'
   ```

6. Si aceptaste: la portada aparece en `/blog/<slug>` con la leyenda «Imagen generada con IA» tras la regeneración de ISR (unos 60 s; ver paso 20.6), y `curl -sSI https://storage.googleapis.com/<FILES_BUCKET>/covers/<post>/<archivo>` responde 200 con su `Content-Type`.

### Apagar las portadas

Inmediato: `gcloud run services update api --region="$REGION" --update-env-vars=IMAGES_ENABLED=false` (el admin deja de ofrecer generar al recargar; las portadas ya aceptadas siguen visibles). El mismo día, un PR con `IMAGES_ENABLED: "false"`; el secreto puede quedarse montado. Hasta que ese PR esté en `main`, no lances `deploy-api`: aplica `production.env.yaml` completo y las volvería a encender. Si el token se filtró, revócalo en *API Tokens → Roll* o *Delete* antes que nada.

### Rotar el token

Crea uno nuevo con los mismos permisos (21.2), cárgalo como versión nueva y vuelve a desplegar (Cloud Run lee `latest` al arrancar cada instancia). Después borra el viejo en Cloudflare.

```sh
read -rs CLOUDFLARE_AI_TOKEN && printf '%s' "$CLOUDFLARE_AI_TOKEN" \
  | gcloud secrets versions add cloudflare-ai-token --data-file=- ; unset CLOUDFLARE_AI_TOKEN
```

## Recuperar el acceso al admin

Si no puedes entrar al admin (contraseña olvidada o filtrada), sigue el [runbook de recuperación](recuperar-acceso-admin.md): `make reset-admin-password` contra Atlas, con la URI de Secret Manager (ADR-032).

## Reversión

**API (Cloud Run):** devuelve el tráfico a la revisión anterior. No hace falta reconstruir nada.

```sh
gcloud run revisions list --service=api --region="$REGION"
gcloud run services update-traffic api --region="$REGION" --to-revisions=<REVISION_ANTERIOR>=100
```

Mientras el tráfico esté fijado a una revisión, un despliegue nuevo no lo recibe. Cuando el arreglo esté en `main` y desplegado, vuelve a la más reciente:

```sh
gcloud run services update-traffic api --region="$REGION" --to-latest
```

**Comentarios:** ver «Apagar los comentarios» en el paso 20.

**Web y admin (Vercel):** en el proyecto, *Deployments*, el despliegue anterior → *Instant Rollback*. Es inmediato y no reconstruye. Vercel deja de promover automáticamente los despliegues nuevos hasta que lo deshagas desde el mismo menú.

**Base de datos (Atlas):** solo si hay datos dañados. Primero restaura en local para comprobar el archivo:

```sh
gcloud storage cp gs://<BACKUP_BUCKET>/mongo-<FECHA>.archive.gz .
mongorestore --uri="mongodb://root:<contraseña-local>@127.0.0.1:27017/?authSource=admin" \
  --archive=mongo-<FECHA>.archive.gz --gzip --drop --nsInclude='personal_blog.*'
```

En producción, el mismo comando con la URI de Atlas de un usuario con permiso de escritura (escríbela con `read -rs`, no en la línea de comandos). `--drop` reemplaza las colecciones: todo lo escrito después del respaldo se pierde.

**Secretos:** agrega una versión nueva con el valor anterior (`gcloud secrets versions add <secreto> --data-file=-`, escrito con `read -rs`) y vuelve a desplegar o crea una revisión nueva (`gcloud run services update api --region="$REGION"`): cada instancia lee `latest` al arrancar. Después deshabilita la versión mala: `gcloud secrets versions disable <N> --secret=<secreto>`. No deshabilites la versión `latest` sin agregar otra: el servicio dejaría de arrancar.
