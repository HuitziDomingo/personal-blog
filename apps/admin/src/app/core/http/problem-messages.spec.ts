import { HttpErrorResponse, HttpHeaders } from '@angular/common/http';

import { problemMessage } from './problem-messages';

function httpError(status: number, headers: Record<string, string> = {}): HttpErrorResponse {
  return new HttpErrorResponse({ status, headers: new HttpHeaders(headers) });
}

/** El 404 de un recurso, como lo responde la API. */
function notFound(detail?: string): HttpErrorResponse {
  return new HttpErrorResponse({ status: 404, error: { status: 404, title: 'Not Found', ...(detail ? { detail } : {}) } });
}

describe('problemMessage', () => {
  it('traduce cada estado', () => {
    expect(problemMessage(httpError(0))).toContain('No se pudo conectar');
    expect(problemMessage(httpError(400))).toBe('Revisa los datos enviados.');
    expect(problemMessage(httpError(400), 'login')).toBe('Revisa el email y la contraseña.');
    expect(problemMessage(httpError(401), 'login')).toBe('Email o contraseña incorrectos.');
    expect(problemMessage(httpError(401))).toBe('Tu sesión expiró. Inicia sesión de nuevo.');
    expect(problemMessage(httpError(403))).toBe('El servidor rechazó la petición desde este sitio.');
    expect(problemMessage(notFound())).toBe('No se encontró lo que buscabas.');
    expect(problemMessage(notFound(), 'post')).toBe('El post no existe o ya no está disponible.');
    expect(problemMessage(httpError(409))).toBe('La petición choca con el estado actual de los datos.');
    expect(problemMessage(httpError(409), 'post')).toBe('El slug ya está en uso o ya no se puede cambiar.');
    expect(problemMessage(httpError(400), 'post')).toBe('Revisa los datos enviados.');
    expect(problemMessage(httpError(413))).toBe('Los datos enviados son demasiado grandes.');
    expect(problemMessage(httpError(500))).toBe('Error inesperado del servidor. Inténtalo de nuevo.');
    expect(problemMessage(new Error('boom'))).toBe('Error inesperado del servidor. Inténtalo de nuevo.');
  });

  it('distingue el 404 de una ruta sin desplegar del de un recurso (BLOG-251)', () => {
    const missing = 'La API todavía no tiene esta función; espera al despliegue.';
    const withBody = (error: unknown) => new HttpErrorResponse({ status: 404, error });

    for (const context of ['generic', 'post', 'cover', 'agent', 'work', 'comment', 'cv', 'password'] as const) {
      expect(problemMessage(notFound('route not found'), context)).toBe(missing);
      expect(problemMessage(notFound(), context)).not.toBe(missing);
    }
    // Sin el problem+json de la API: lo respondió otro servidor.
    expect(problemMessage(withBody(null), 'post')).toBe(missing);
    expect(problemMessage(withBody('<html>404</html>'), 'post')).toBe(missing);
  });

  it('traduce los rechazos del cambio de contraseña por su detail (ADR-032)', () => {
    const withDetail = (detail: string) =>
      new HttpErrorResponse({ status: 400, error: { detail }, headers: new HttpHeaders() });

    expect(problemMessage(withDetail('current password is incorrect'), 'password')).toBe('La contraseña actual no es correcta.');
    expect(problemMessage(withDetail('new password must differ from the current one'), 'password')).toBe(
      'La contraseña nueva debe ser distinta de la actual.',
    );
    expect(problemMessage(withDetail('new password is too short'), 'password')).toBe(
      'La contraseña nueva debe tener al menos 14 caracteres.',
    );
    expect(problemMessage(withDetail('new password is too long'), 'password')).toContain('72 bytes');
    expect(problemMessage(withDetail('invalid request body'), 'password')).toBe(
      'Revisa los datos: la contraseña nueva debe tener entre 14 y 72 caracteres.',
    );
    expect(problemMessage(notFound(), 'password')).toBe(
      'No se pudo cambiar la contraseña: el servicio no está disponible. Inténtalo más tarde.',
    );
    expect(problemMessage(notFound(), 'password')).not.toContain('No se encontró');
    expect(problemMessage(httpError(429, { 'Retry-After': '600' }), 'password')).toBe(
      'Demasiados intentos de cambiar la contraseña. Inténtalo de nuevo en 10 minutos.',
    );
  });

  it('traduce los errores de la cola de comentarios', () => {
    const withDetail = (status: number, detail: string) =>
      new HttpErrorResponse({ status, error: { detail }, headers: new HttpHeaders() });

    expect(problemMessage(notFound(), 'comment')).toContain('El comentario ya no existe');
    expect(problemMessage(httpError(400), 'comment')).toContain('entre 1 y 2000 caracteres');
    expect(problemMessage(withDetail(503, 'comment moderation is disabled'), 'comment')).toContain(
      'La moderación con IA está desactivada',
    );
    expect(problemMessage(withDetail(503, 'comment moderation is unavailable'), 'comment')).toContain(
      'El análisis no está disponible ahora',
    );
    expect(problemMessage(httpError(503), 'comment')).toContain('El análisis no está disponible ahora');
    expect(problemMessage(httpError(429), 'comment')).toBe('Demasiados intentos. Inténtalo de nuevo más tarde.');
  });

  it('el 429 dice cuánto esperar según Retry-After', () => {
    const wait = (retryAfter: string) => problemMessage(httpError(429, { 'Retry-After': retryAfter }));

    expect(wait('1')).toBe('Demasiados intentos. Inténtalo de nuevo en 1 segundo.');
    expect(wait('12')).toBe('Demasiados intentos. Inténtalo de nuevo en 12 segundos.');
    expect(wait('60')).toBe('Demasiados intentos. Inténtalo de nuevo en 1 minuto.');
    expect(wait('61')).toBe('Demasiados intentos. Inténtalo de nuevo en 2 minutos.');
    expect(wait('900')).toBe('Demasiados intentos. Inténtalo de nuevo en 15 minutos.');
  });

  it('el 429 sin un Retry-After válido no da tiempo', () => {
    const later = 'Demasiados intentos. Inténtalo de nuevo más tarde.';

    expect(problemMessage(httpError(429))).toBe(later);
    expect(problemMessage(httpError(429, { 'Retry-After': 'Wed, 21 Oct 2026 07:28:00 GMT' }))).toBe(later);
    expect(problemMessage(httpError(429, { 'Retry-After': '0' }))).toBe(later);
  });

  describe('asistente', () => {
    const unavailable = (detail?: string) =>
      problemMessage(new HttpErrorResponse({ status: 503, error: detail === undefined ? null : { status: 503, detail } }), 'assistant');

    it('distingue los 503 por el detail del problem', () => {
      expect(unavailable('writing assistant is disabled')).toBe('El asistente está desactivado en la API.');
      expect(unavailable('writing assistant returned an invalid suggestion, try again')).toBe(
        'El asistente devolvió una sugerencia que no cumple las reglas. Inténtalo de nuevo.',
      );
      const notAvailable =
        'El asistente no está disponible ahora (el proveedor falló o agotó su cuota). Inténtalo de nuevo en unos minutos.';
      expect(unavailable('writing assistant is unavailable, try again later')).toBe(notAvailable);
      expect(unavailable('something new')).toBe(notAvailable);
      expect(unavailable()).toBe(notAvailable);
    });

    it('el 429 dice que fueron demasiadas sugerencias y cuánto esperar', () => {
      expect(problemMessage(httpError(429, { 'Retry-After': '30' }), 'assistant')).toBe(
        'Pediste demasiadas sugerencias seguidas. Inténtalo de nuevo en 30 segundos.',
      );
      expect(problemMessage(httpError(429), 'assistant')).toBe('Pediste demasiadas sugerencias seguidas. Inténtalo de nuevo más tarde.');
    });

    it('el 400 explica qué revisar; fuera del asistente, el 503 sigue siendo inesperado', () => {
      expect(problemMessage(httpError(400), 'assistant')).toBe(
        'El asistente no aceptó el borrador. Revisa que tenga contenido y que no sea demasiado largo.',
      );
      expect(problemMessage(httpError(503))).toBe('Error inesperado del servidor. Inténtalo de nuevo.');
    });

    it('el 502 y el 504 de un proxy dicen que el asistente no está disponible; fuera del asistente, inesperado', () => {
      const notAvailable =
        'El asistente no está disponible ahora (el proveedor falló o agotó su cuota). Inténtalo de nuevo en unos minutos.';
      expect(problemMessage(httpError(502), 'assistant')).toBe(notAvailable);
      expect(problemMessage(httpError(504), 'assistant')).toBe(notAvailable);
      expect(problemMessage(httpError(504), 'rag')).toBe(notAvailable);
      expect(problemMessage(httpError(504))).toBe('Error inesperado del servidor. Inténtalo de nuevo.');
    });
  });

  describe('portadas (ADR-026)', () => {
    const problem = (status: number, detail?: string) =>
      problemMessage(new HttpErrorResponse({ status, error: detail === undefined ? null : { status, detail } }), 'cover');

    it('distingue los 503 por el detail del problem', () => {
      expect(problem(503, 'image generation is disabled')).toBe(
        'Las portadas con IA están desactivadas en la API (IMAGES_ENABLED=false).',
      );
      expect(problem(503, 'image generation quota exhausted, try again tomorrow')).toBe(
        'Se agotó la cuota diaria de imágenes del proveedor. Inténtalo de nuevo mañana.',
      );
      expect(problem(503, 'cover storage is unavailable, try again later')).toContain('No se pudo guardar la portada');
      expect(problem(503, 'writing assistant is disabled')).toContain('sin él no hay idea para la portada');
      const notAvailable =
        'No se pudo generar la portada ahora (el proveedor falló o tardó demasiado). Inténtalo de nuevo en unos minutos.';
      expect(problem(503, 'image generation is unavailable, try again later')).toBe(notAvailable);
      expect(problem(503)).toBe(notAvailable);
      expect(problem(504)).toBe(notAvailable);
    });

    it('el 400 distingue la vista previa vencida del texto alternativo rechazado', () => {
      expect(problem(400, 'invalid or expired cover preview')).toBe(
        'La vista previa venció (dura 30 minutos) o ya no es válida. Genera otra.',
      );
      expect(problem(400, 'request body has an error')).toContain('Revisa el texto alternativo');
    });

    it('traduce el 400 y el 503 de una portada subida (ADR-042)', () => {
      expect(
        problem(400, 'cover must be a JPEG or PNG uploaded with POST /api/v1/admin/images, at least 512 px on its shortest side'),
      ).toContain('La imagen no sirve como portada');
      expect(problem(503, 'file storage is not configured')).toContain('FILES_STORE');
      expect(problem(503, 'file storage is unavailable')).toContain('No se pudo leer la imagen del almacén');
    });

    it('el 429 dice que fueron demasiadas portadas y el 404 que el post no existe', () => {
      expect(problemMessage(httpError(429, { 'Retry-After': '30' }), 'cover')).toBe(
        'Generaste demasiadas portadas seguidas. Inténtalo de nuevo en 30 segundos.',
      );
      expect(problemMessage(notFound(), 'cover')).toBe('El post no existe o ya no está disponible.');
      expect(problem(413)).toBe('La imagen de la vista previa es demasiado grande para guardarla.');
    });
  });
});
