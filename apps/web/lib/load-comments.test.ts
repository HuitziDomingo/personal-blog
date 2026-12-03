import { describe, expect, it, vi } from 'vitest';

import { ApiUnavailableError, type PublicCommentPage } from './api';
import { loadApprovedComments } from './load-comments';

const page: PublicCommentPage = { items: [], total: 0, limit: 100, offset: 0, aiModeration: false };

describe('loadApprovedComments: la página del post nunca cae por los comentarios', () => {
  it('devuelve la página de la API', async () => {
    expect(await loadApprovedComments(() => Promise.resolve(page), () => undefined)).toBe(page);
  });

  it.each([
    ['API caída', new ApiUnavailableError(null, 'GET /comments: network error')],
    ['un 503', new ApiUnavailableError(503, 'GET /comments: 503')],
    ['una respuesta que no es JSON', new SyntaxError('Unexpected token < in JSON')],
  ])('%s: null', async (_, error) => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);

    expect(await loadApprovedComments(() => Promise.reject(error), () => undefined)).toBeNull();
    expect(warn).toHaveBeenCalledOnce();
    warn.mockRestore();
  });

  it('los errores internos de Next siguen su camino', async () => {
    const internal = new Error('NEXT_NOT_FOUND');
    const rethrow = (error: unknown) => {
      if (error === internal) {
        throw internal;
      }
    };

    await expect(loadApprovedComments(() => Promise.reject(internal), rethrow)).rejects.toBe(internal);
  });
});
