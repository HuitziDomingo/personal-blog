import { HttpErrorResponse } from '@angular/common/http';

export type ProblemContext =
  | 'login'
  | 'post'
  | 'cover'
  | 'assistant'
  | 'rag'
  | 'comment'
  | 'cv'
  | 'image'
  | 'password'
  | 'agent'
  | 'work'
  | 'generic';

const UNEXPECTED = 'Error inesperado del servidor. Inténtalo de nuevo.';
const ROUTE_MISSING = 'La API todavía no tiene esta función; espera al despliegue.';
const PASSWORD_UNAVAILABLE = 'No se pudo cambiar la contraseña: el servicio no está disponible. Inténtalo más tarde.';
const COVER_NOT_AVAILABLE =
  'No se pudo generar la portada ahora (el proveedor falló o tardó demasiado). Inténtalo de nuevo en unos minutos.';
const AGENT_NOT_REACHED =
  'La API no respondió a tiempo. La ejecución pudo terminar igual: revisa la lista de ejecuciones antes de relanzarla.';
const ASSISTANT_NOT_AVAILABLE =
  'El asistente no está disponible ahora (el proveedor falló o agotó su cuota). Inténtalo de nuevo en unos minutos.';

/**
 * Traduce un error de la API a un mensaje en español. La API responde
 * problem+json en inglés (CLAUDE.md); el mensaje se decide por el estado HTTP.
 */
export function problemMessage(error: unknown, context: ProblemContext = 'generic'): string {
  if (!(error instanceof HttpErrorResponse)) {
    return UNEXPECTED;
  }

  switch (error.status) {
    case 0:
      return 'No se pudo conectar con el servidor. Revisa tu conexión e inténtalo de nuevo.';
    case 400:
      if (context === 'agent') {
        return 'El agente no aceptó el borrador. Revisa que tenga contenido, que no pase de 50 000 caracteres y que el título, el extracto y las etiquetas no superen sus límites.';
      }
      if (context === 'assistant') {
        return 'El asistente no aceptó el borrador. Revisa que tenga contenido y que no sea demasiado largo.';
      }
      if (context === 'cv') {
        return 'El archivo no es un PDF válido.';
      }
      if (context === 'image') {
        return 'La imagen debe ser un JPEG o un PNG de 4096 px por lado como máximo.';
      }
      if (context === 'password') {
        return passwordRejected(error);
      }
      if (context === 'cover') {
        return coverRejected(error);
      }
      if (context === 'comment') {
        return 'No se pudo responder: la respuesta debe tener entre 1 y 2000 caracteres, y solo se responde a comentarios aprobados que no son respuestas.';
      }
      if (context === 'work') {
        return workRejected(error);
      }
      return context === 'login' ? 'Revisa el email y la contraseña.' : 'Revisa los datos enviados.';
    case 401:
      return context === 'login'
        ? 'Email o contraseña incorrectos.'
        : 'Tu sesión expiró. Inicia sesión de nuevo.';
    case 403:
      return 'El servidor rechazó la petición desde este sitio.';
    case 404:
      if (isMissingRoute(error)) {
        return ROUTE_MISSING;
      }
      if (context === 'comment') {
        return 'El comentario ya no existe. Puede que se haya borrado o que la lista haya cambiado.';
      }
      if (context === 'cv') {
        return 'Esa versión del CV ya no existe. Recarga la lista.';
      }
      if (context === 'agent') {
        return 'El post o la ejecución ya no existe (las ejecuciones se borran a los 30 días). Recarga la lista.';
      }
      if (context === 'password') {
        // La sesión es válida, así que el 404 es la ruta, en una API anterior
        // al `detail` de ROUTE_NOT_FOUND. No hay nada «que buscar».
        return PASSWORD_UNAVAILABLE;
      }
      if (context === 'work') {
        return 'El trabajo no existe o ya no está disponible.';
      }
      return context === 'post' || context === 'cover'
        ? 'El post no existe o ya no está disponible.'
        : 'No se encontró lo que buscabas.';
    case 409:
      return context === 'post' || context === 'work'
        ? 'El slug ya está en uso o ya no se puede cambiar.'
        : 'La petición choca con el estado actual de los datos.';
    case 413:
      if (context === 'cover') {
        return 'La imagen de la vista previa es demasiado grande para guardarla.';
      }
      if (context === 'image') {
        return 'La imagen pesa más de 2 MB.';
      }
      return context === 'cv' ? 'El PDF pesa más de 2 MB.' : 'Los datos enviados son demasiado grandes.';
    case 429:
      return tooManyRequests(error.headers.get('Retry-After'), context);
    case 502:
    case 504:
      // Un proxy delante de la API cortó o no la alcanzó: el asistente no llegó a responder.
      if (context === 'assistant' || context === 'rag') {
        return ASSISTANT_NOT_AVAILABLE;
      }
      if (context === 'agent') {
        return AGENT_NOT_REACHED;
      }
      return context === 'cover' ? COVER_NOT_AVAILABLE : UNEXPECTED;
    case 503:
      if (context === 'assistant' || context === 'rag') {
        return assistantUnavailable(error);
      }
      if (context === 'cv') {
        return fileStorageUnavailable(error, 'el PDF');
      }
      if (context === 'image') {
        return fileStorageUnavailable(error, 'la imagen');
      }
      if (context === 'cover') {
        return coverUnavailable(error);
      }
      if (context === 'agent') {
        return detailOf(error) === AGENT_DISABLED ? AGENT_DISABLED_MESSAGE : AGENT_NOT_REACHED;
      }
      return context === 'comment' ? moderationUnavailable(error) : UNEXPECTED;
    default:
      return UNEXPECTED;
  }
}

// Retry-After llega en segundos (ADR-010). Si falta, no es un entero positivo
// o es una fecha HTTP, el mensaje no da el tiempo.
function tooManyRequests(retryAfter: string | null, context: ProblemContext): string {
  // El reindexado comparte el límite del asistente (ADR-027).
  const prefix =
    context === 'assistant'
      ? 'Pediste demasiadas sugerencias seguidas.'
      : context === 'rag'
        ? 'Hiciste demasiadas peticiones al asistente seguidas.'
        : context === 'password'
          ? 'Demasiados intentos de cambiar la contraseña.'
          : context === 'cover'
            ? 'Generaste demasiadas portadas seguidas.'
            : context === 'agent'
              ? 'Lanzaste el agente demasiadas veces seguidas o llegaste al tope diario de revisiones.'
              : context === 'image'
                ? 'Subiste demasiadas imágenes seguidas.'
                : 'Demasiados intentos.';
  const seconds = retryAfter === null ? Number.NaN : Number(retryAfter);
  if (!Number.isInteger(seconds) || seconds < 1) {
    return `${prefix} Inténtalo de nuevo más tarde.`;
  }

  return `${prefix} Inténtalo de nuevo en ${formatWait(seconds)}.`;
}

// Los `detail` del 503 del asistente (AssistantUnavailable en openapi.yaml,
// que dice que `detail` distingue el caso). Si llega otro, el mensaje es el
// de «no disponible».
const ASSISTANT_DISABLED = 'writing assistant is disabled';
const ASSISTANT_INVALID_OUTPUT = 'writing assistant returned an invalid suggestion, try again';
// RagUnavailable en openapi.yaml (ADR-027).
const RAG_DISABLED = 'rag is disabled';

function assistantUnavailable(error: HttpErrorResponse): string {
  switch (detailOf(error)) {
    case ASSISTANT_DISABLED:
      return 'El asistente está desactivado en la API.';
    case ASSISTANT_INVALID_OUTPUT:
      return 'El asistente devolvió una sugerencia que no cumple las reglas. Inténtalo de nuevo.';
    case RAG_DISABLED:
      return 'El contexto de tus posts está desactivado en la API (RAG_ENABLED=false).';
    default:
      return ASSISTANT_NOT_AVAILABLE;
  }
}

// El `detail` del 503 del agente (AgentUnavailable en openapi.yaml, ADR-035).
// Los fallos de Gemini no son un 503: van en el `status` de la ejecución.
export const AGENT_DISABLED = 'editorial agent is disabled';
export const AGENT_DISABLED_MESSAGE =
  'El agente editorial está apagado en la API (AGENT_ENABLED=false). Cuando se encienda, podrás revisar el borrador desde aquí.';

// Los `detail` del 400 de changePassword (openapi.yaml, ADR-032). Si llega
// otro, el validador del contrato rechazó el cuerpo.
const PASSWORD_DETAILS: Readonly<Record<string, string>> = {
  'current password is incorrect': 'La contraseña actual no es correcta.',
  'new password must differ from the current one': 'La contraseña nueva debe ser distinta de la actual.',
  'new password is too short': 'La contraseña nueva debe tener al menos 14 caracteres.',
  'new password is too long':
    'La contraseña nueva es demasiado larga: el máximo es 72 bytes, y los acentos y emojis ocupan más de uno.',
};

function passwordRejected(error: HttpErrorResponse): string {
  return (
    PASSWORD_DETAILS[detailOf(error)] ??
    'Revisa los datos: la contraseña nueva debe tener entre 14 y 72 caracteres.'
  );
}

const FILE_STORAGE_DISABLED_DETAIL = 'file storage is not configured';

// Los `detail` del 503 de las portadas (ImagesUnavailable en openapi.yaml,
// ADR-026). La vista previa pasa antes por Gemini, así que también puede
// llegar el 503 del asistente. Si llega otro, el de «no disponible».
const COVER_DETAILS: Readonly<Record<string, string>> = {
  'image generation is disabled': 'Las portadas con IA están desactivadas en la API (IMAGES_ENABLED=false).',
  'image generation quota exhausted, try again tomorrow':
    'Se agotó la cuota diaria de imágenes del proveedor. Inténtalo de nuevo mañana.',
  'cover storage is unavailable, try again later':
    'No se pudo guardar la portada en el almacén. La vista previa sigue aquí: inténtalo de nuevo en unos minutos.',
  [ASSISTANT_DISABLED]: 'El asistente está desactivado en la API: sin él no hay idea para la portada.',
  [ASSISTANT_INVALID_OUTPUT]: 'El asistente propuso una idea de portada que no cumple las reglas. Inténtalo de nuevo.',
  // setUploadedCover (ADR-042): la portada subida lee la imagen del almacén.
  [FILE_STORAGE_DISABLED_DETAIL]:
    'La API no tiene almacenamiento de archivos configurado (FILES_STORE): no se puede usar una portada propia.',
  'file storage is unavailable': 'No se pudo leer la imagen del almacén. Inténtalo de nuevo en unos minutos.',
};

function coverUnavailable(error: HttpErrorResponse): string {
  return COVER_DETAILS[detailOf(error)] ?? COVER_NOT_AVAILABLE;
}

// El 400 de acceptCover: la firma de la vista previa venció o no coincide, o
// el validador del contrato rechazó el texto alternativo. El de
// setUploadedCover: la imagen no es una subida válida como portada (ADR-042).
const INVALID_COVER_PREVIEW = 'invalid or expired cover preview';
const INVALID_UPLOADED_COVER =
  'cover must be a JPEG or PNG uploaded with POST /api/v1/admin/images, at least 512 px on its shortest side';

function coverRejected(error: HttpErrorResponse): string {
  switch (detailOf(error)) {
    case INVALID_COVER_PREVIEW:
      return 'La vista previa venció (dura 30 minutos) o ya no es válida. Genera otra.';
    case INVALID_UPLOADED_COVER:
      return 'La imagen no sirve como portada: debe ser un JPEG o un PNG subido desde aquí, con al menos 512 px en su lado más corto.';
    default:
      return 'Revisa el texto alternativo: entre 1 y 250 caracteres, solo letras, números y puntuación básica.';
  }
}

// Los `detail` del 503 de la moderación (ModerationUnavailable en
// openapi.yaml). Si llega otro, el mensaje es el de «no disponible».
const MODERATION_DISABLED = 'comment moderation is disabled';

function moderationUnavailable(error: HttpErrorResponse): string {
  return detailOf(error) === MODERATION_DISABLED
    ? 'La moderación con IA está desactivada en la API. Puedes aprobar o rechazar sin análisis.'
    : 'El análisis no está disponible ahora (el modelo falló o agotó su cuota). Inténtalo de nuevo en unos minutos.';
}

// Los `detail` del 503 del almacenamiento (FileStorageUnavailable en
// openapi.yaml).
const FILE_STORAGE_DISABLED = FILE_STORAGE_DISABLED_DETAIL;

function fileStorageUnavailable(error: HttpErrorResponse, what: 'el PDF' | 'la imagen'): string {
  return detailOf(error) === FILE_STORAGE_DISABLED
    ? `La API no tiene almacenamiento de archivos configurado (FILES_STORE): no se puede subir ${what}.`
    : `No se pudo guardar ${what}. Inténtalo de nuevo en unos minutos.`;
}

// El `detail` del 404 de una ruta que la API desplegada no tiene (Problem en
// openapi.yaml). El 404 de un recurso es un problem+json sin ese `detail`; uno
// sin problem+json no lo respondió nuestra API, así que tampoco es un recurso.
const ROUTE_NOT_FOUND = 'route not found';

function isMissingRoute(error: HttpErrorResponse): boolean {
  const body: unknown = error.error;
  return typeof body !== 'object' || body === null || detailOf(error) === ROUTE_NOT_FOUND;
}

function detailOf(error: HttpErrorResponse): string {
  const body: unknown = error.error;
  return typeof body === 'object' && body !== null && 'detail' in body && typeof body.detail === 'string'
    ? body.detail
    : '';
}

/** Una espera en segundos, en palabras: segundos, minutos o, desde hora y media, horas. */
export function formatWait(seconds: number): string {
  if (seconds < 60) {
    return seconds === 1 ? '1 segundo' : `${seconds} segundos`;
  }
  if (seconds >= 5400) {
    return `${Math.ceil(seconds / 3600)} horas`;
  }

  const minutes = Math.ceil(seconds / 60);

  return minutes === 1 ? '1 minuto' : `${minutes} minutos`;
}

// Los `detail` del 400 de los trabajos: los errores de dominio de
// services/api/internal/domain/work.go (ADR-041). Si llega otro, el validador
// del contrato rechazó el cuerpo.
const WORK_DETAILS: Readonly<Record<string, string>> = {
  'publishing a work needs title, summary and content in both es and en, and the cover alt in both languages':
    'Para publicar hacen falta el título, el resumen y la descripción en español y en inglés, y el texto alternativo de la portada en los dos idiomas.',
  'links and cover must use https (http only for localhost)':
    'Los enlaces y la portada deben usar https:// (http:// solo en localhost). No se aceptan mailto: ni tel:.',
  'dates must be YYYY-MM and endDate cannot be before startDate':
    'Las fechas van como AAAA-MM y la de fin no puede ser anterior a la de inicio.',
  'order must list every work exactly once':
    'La lista de trabajos cambió mientras la ordenabas. Recárgala e inténtalo de nuevo.',
  'too many works': 'Ya hay 100 trabajos, el máximo.',
};

function workRejected(error: HttpErrorResponse): string {
  return WORK_DETAILS[detailOf(error)] ?? 'Revisa los datos del trabajo.';
}
