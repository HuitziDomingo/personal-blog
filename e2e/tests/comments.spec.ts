import { mkdirSync } from 'node:fs';
import { join } from 'node:path';

import { expect, Page, test } from '@playwright/test';

import { openAdmin, Post, run } from './support';

// La sesión de admin compartida (admin-session.setup.ts): sin login propio.
test.use({ storageState: run.adminSession });

type PublicCommentPage = import('@personal-blog/api-types').components['schemas']['PublicCommentPage'];

const webUrl = process.env['E2E_WEB_URL'];

/**
 * Capturas para la revisión humana del flujo: solo con E2E_SCREENSHOTS_DIR. En
 * una corrida normal no escriben nada.
 */
async function shot(page: Page, name: string): Promise<void> {
  const dir = process.env['E2E_SCREENSHOTS_DIR'];
  if (!dir) {
    return;
  }
  mkdirSync(dir, { recursive: true });
  await page.screenshot({ path: join(dir, `${name}.png`), fullPage: false });
}

// Comentarios de punta a punta (ADR-022): la web los envía desde el navegador
// a la API, quedan pendientes, el admin los aprueba o rechaza y la web muestra
// solo los aprobados. Hace un solo login: los E2E comparten el límite de 5 por
// minuto. Envía 4 comentarios desde la misma IP: el cuarto choca con el límite
// de 3 cada 10 minutos.
test('comentarios: envío en la web, cola del admin y publicación', async ({ page, browser }) => {
  test.skip(!webUrl, 'Falta E2E_WEB_URL: corre los E2E con make e2e');
  test.setTimeout(180_000);

  const slug = `e2e-comentarios-${Date.now()}`;
  const postUrl = `${webUrl}/blog/${slug}`;
  const es = { name: 'Ana López', content: '¡Muy buen post! ¿Funciona igual con `pnpm`?' };
  // El texto en inglés lleva HTML: debe verse como texto, nunca ejecutarse.
  const en = { name: 'John <b>Doe</b>', content: 'Great post! <img src=x onerror="window.__xss=1"> <script>window.__xss=1</script>' };
  let postId = '';

  // El lector no tiene sesión: su propio contexto, sin las cookies del admin.
  const reader = await (await browser.newContext()).newPage();
  // next dev guarda los fetch con revalidate (el ISR de 60 s) igual que
  // producción; con no-cache en la petición de la página los pide de nuevo, y
  // el test ve un aprobado al recargar sin esperar un minuto. Solo a la página
  // de la web: en el POST a la API, Cache-Control forzaría un preflight.
  await reader.route(`${webUrl}/blog/**`, (route) =>
    route.continue({ headers: { ...route.request().headers(), 'cache-control': 'no-cache' } }),
  );
  const dialogs: string[] = [];
  reader.on('dialog', (dialog) => {
    dialogs.push(dialog.message());
    void dialog.dismiss();
  });
  const comments = reader.getByRole('region', { name: /Comentarios/ });
  const form = reader.getByRole('form', { name: 'Escribir un comentario' });

  async function submit(name: string, content: string, trap = '') {
    await form.getByLabel('Nombre').fill(name);
    await form.getByLabel('Comentario', { exact: true }).fill(content);
    if (trap) {
      // Como un bot: llena el campo trampa, que una persona no ve.
      await form.locator('input[name="website"]').fill(trap, { force: true });
    }
    const response = reader.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith(`/posts/${slug}/comments`));
    await form.getByRole('button', { name: 'Enviar comentario' }).click();
    return response;
  }

  await test.step('el admin publica un post', async () => {
    await openAdmin(page);
    const created = await page.request.post(`${run.apiUrl}/api/v1/admin/posts`, {
      data: { title: `Comentarios ${slug}`, slug, content: '# Hola\n\nUn post para comentar.\n', status: 'published' },
    });
    expect(created.status()).toBe(201);
    postId = ((await created.json()) as Post).id;
  });

  await test.step('el post muestra la sección vacía con el aviso de privacidad', async () => {
    await reader.goto(postUrl);
    await expect(comments.getByRole('heading', { name: 'Comentarios (0)' })).toBeVisible();
    await expect(form).toContainText('No pedimos tu correo.');
    // La API de E2E corre con COMMENTS_MODERATION_ENABLED=false.
    await expect(form).toContainText('León revisa cada comentario antes de publicarlo.');
    await expect(form).not.toContainText('Gemini');
  });

  await test.step('un comentario en español queda en revisión', async () => {
    const response = await submit(es.name, es.content);
    expect(response.status()).toBe(202);
    await expect(comments.getByRole('status')).toContainText(`Gracias, ${es.name}. Tu comentario está en revisión.`);
    await expect(comments.getByText('Pendiente · solo tú lo ves')).toBeVisible();
    await shot(reader, '01-web-envio-es-pendiente');
  });

  await test.step('un comentario en inglés con HTML también', async () => {
    const response = await submit(en.name, en.content);
    expect(response.status()).toBe(202);
    await expect(comments.getByRole('status')).toContainText(`Gracias, ${en.name}.`);
    await shot(reader, '02-web-envio-en-pendiente');
  });

  await test.step('el campo trampa recibe la misma respuesta, pero no se guarda', async () => {
    const response = await submit('Bot', 'Compra seguidores baratos', 'https://spam.example');
    expect(response.status()).toBe(202);
    await expect(comments.getByRole('status')).toContainText('Tu comentario está en revisión.');
  });

  await test.step('el cuarto envío seguido choca con el límite por IP y lo dice', async () => {
    const response = await submit('Ana López', 'Otro más');
    expect(response.status()).toBe(429);
    const alert = comments.getByRole('alert');
    await expect(alert).toContainText('Enviaste varios comentarios seguidos.');
    // Retry-After cruza CORS (Access-Control-Expose-Headers): sin él, diría
    // «unos minutos».
    await expect(alert).toContainText(/Espera (un minuto|unos \d+ minutos) antes/);
    await expect(form.getByLabel('Comentario', { exact: true })).toHaveValue('Otro más');
    await shot(reader, '03-web-limite-por-ip');
  });

  await test.step('nada se publica sin aprobación', async () => {
    await reader.reload();
    await expect(comments.getByRole('heading', { name: 'Comentarios (0)' })).toBeVisible();
    await expect(comments.getByText(es.name)).toHaveCount(0);
    const html = await (await reader.request.get(postUrl, { headers: { 'cache-control': 'no-cache' } })).text();
    expect(html).not.toContain(es.content);
  });

  const queue = page.getByRole('list', { name: 'Pendientes' });
  const card = (name: string) => page.getByRole('article', { name });

  await test.step('la cola del admin tiene los dos, sin el del campo trampa', async () => {
    await page.goto('/comments');
    await expect(queue).toBeVisible();
    await expect(card(es.name)).toBeVisible();
    await expect(card(en.name)).toContainText('<script>');
    await expect(page.getByRole('article', { name: 'Bot' })).toHaveCount(0);
    await shot(page, '04-admin-cola-pendientes');
  });

  await test.step('aprueba el de español y rechaza el de inglés', async () => {
    await card(es.name).getByRole('button', { name: 'Aprobar y publicar' }).click();
    await expect(page.getByText(`Se aprobó el comentario de ${es.name}: ya se ve en el post.`)).toBeVisible();
    await shot(page, '05-admin-aprobado');
    await card(en.name).getByRole('button', { name: 'Rechazar' }).click();
    await expect(page.getByText(`Se rechazó el comentario de ${en.name}.`)).toBeVisible();
    await shot(page, '06-admin-rechazado');
  });

  await test.step('la web muestra solo el aprobado, como texto', async () => {
    await reader.reload();
    await expect(comments.getByRole('heading', { name: 'Comentarios (1)' })).toBeVisible();
    await expect(comments.getByRole('article').filter({ hasText: es.name })).toContainText('¡Muy buen post!');
    await expect(comments.locator('code', { hasText: 'pnpm' })).toBeVisible();
    await expect(comments.getByText(en.name)).toHaveCount(0);
    await comments.getByRole('article').filter({ hasText: es.name }).scrollIntoViewIfNeeded();
    await shot(reader, '07-web-comentario-publicado');
  });

  await test.step('la lectura pública no expone moderación ni datos del lector', async () => {
    const response = await reader.request.get(`${run.apiUrl}/api/v1/posts/${slug}/comments`);
    const body = (await response.json()) as PublicCommentPage;
    expect(body.total).toBe(1);
    expect(body.aiModeration).toBe(false);
    expect(Object.keys(body.items[0] ?? {}).sort()).toEqual(['byAuthor', 'content', 'createdAt', 'id', 'name']);
  });

  await test.step('el admin aprueba el rechazado con HTML: se ve escapado, sin ejecutarse', async () => {
    await page.goto('/comments?status=rejected');
    await card(en.name).getByRole('button', { name: 'Aprobar' }).click();
    await expect(page.getByText(`Se aprobó el comentario de ${en.name}: ya se ve en el post.`)).toBeVisible();

    await reader.reload();
    const item = comments.getByRole('article').filter({ hasText: 'Great post!' });
    await expect(item).toContainText('<script>window.__xss=1</script>');
    await expect(item).toContainText(en.name);
    await expect(item.locator('script, img, b')).toHaveCount(0);
    expect(await reader.evaluate(() => (window as { __xss?: number }).__xss)).toBeUndefined();
    expect(dialogs).toEqual([]);
    await item.scrollIntoViewIfNeeded();
    await shot(reader, '08-web-html-como-texto');
  });

  await test.step('rechazar un aprobado lo quita del post (no hay borrado)', async () => {
    await page.goto('/comments?status=approved');
    for (const name of [es.name, en.name]) {
      await card(name).getByRole('button', { name: 'Rechazar' }).click();
      await expect(page.getByText(`Se rechazó el comentario de ${name}.`)).toBeVisible();
    }
    await page.goto('/comments?status=rejected');
    await expect(card(es.name)).toBeVisible();
    await shot(page, '09-admin-rechazados-se-borran-a-los-30-dias');

    await reader.reload();
    await expect(comments.getByRole('heading', { name: 'Comentarios (0)' })).toBeVisible();
    await expect(comments.getByRole('article')).toHaveCount(0);
  });

  await test.step('archiva el post', async () => {
    const archived = await page.request.delete(`${run.apiUrl}/api/v1/admin/posts/${postId}`);
    expect(archived.ok()).toBe(true);
  });

  await reader.context().close();
});
