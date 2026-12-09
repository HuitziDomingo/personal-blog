import { expect, test } from '@playwright/test';

import type { components } from '@personal-blog/api-types';

import { openAdmin, Post, run } from './support';

// La sesión de admin compartida (admin-session.setup.ts): sin login propio.
test.use({ storageState: run.adminSession });

type AgentRun = components['schemas']['AgentRun'];

// Smoke del agente editorial por la API (BLOG-207). La API de E2E se compila
// con -tags e2e: el orquestador, las herramientas MCP y la base son reales, y
// el modelo es el guion de internal/agent/e2efake, que nunca llama a Gemini.
// Un marcador en el título del borrador elige otro final. La UI del panel la
// prueba BLOG-198.
test('el agente revisa un borrador y termina en cada estado', async ({ page }) => {
  const id = Date.now();
  // La etiqueta es la consulta de find_related_posts en modo texto: el post
  // publicado la contiene y el borrador también, para el ancla del enlace.
  const tag = `orquesta${id}`;
  const publishedSlug = `e2e-agente-publicado-${id}`;
  let draftId = '';

  const draft = (title: string) => ({
    title,
    excerpt: 'Un borrador para el agente editorial.',
    tags: [tag],
    content: `# Agentes\n\nUn agente usa ${tag} para leer posts. Luego propone cambios.\n`,
  });
  const launch = async (title: string) => {
    const response = await page.request.post(`${run.apiUrl}/api/v1/admin/posts/${draftId}/agent-runs`, { data: draft(title) });
    expect(response.status()).toBe(201);

    return (await response.json()) as AgentRun;
  };

  await test.step('el admin publica un post relacionado y guarda un borrador', async () => {
    await openAdmin(page);
    const published = await page.request.post(`${run.apiUrl}/api/v1/admin/posts`, {
      data: { title: `Orquestación ${id}`, slug: publishedSlug, tags: [tag], content: `# Orquestación\n\nSobre ${tag}.\n`, status: 'published' },
    });
    expect(published.status()).toBe(201);
    const created = await page.request.post(`${run.apiUrl}/api/v1/admin/posts`, {
      data: { title: `Borrador ${id}`, slug: `e2e-agente-borrador-${id}`, content: '# Borrador\n\nSin guardar.\n', status: 'draft' },
    });
    expect(created.status()).toBe(201);
    draftId = ((await created.json()) as Post).id;
  });

  await test.step('sin marcador termina en done con los 3 tipos de sugerencia', async () => {
    const result = await launch('Agentes y herramientas');
    expect(result.status).toBe('done');
    expect(result.discarded).toEqual([]);
    expect(result.suggestions.map((s) => s.kind)).toEqual(['internal_link', 'style_seo', 'cover_idea']);
    expect(result.suggestions[0]).toMatchObject({ slug: publishedSlug, anchorText: tag });
    expect(result.suggestions[1]?.before).toBe(`Un agente usa ${tag} para leer posts.`);
    // Las herramientas son las reales, sobre la base de E2E.
    expect(result.steps.filter((s) => s.kind === 'tool').map((s) => s.tool)).toEqual(['find_related_posts', 'review_style_seo']);

    const stored = await page.request.get(`${run.apiUrl}/api/v1/admin/posts/${draftId}/agent-runs/${result.id}`);
    expect(stored.status()).toBe(200);
    expect(((await stored.json()) as AgentRun).status).toBe('done');
  });

  await test.step('[e2e:cut] agota las vueltas y cierra con sugerencias', async () => {
    const result = await launch('Agentes [e2e:cut]');
    expect(result.status).toBe('cut');
    expect(result.cutReason).toBe('turns');
    expect(result.suggestions).toHaveLength(3);
  });

  await test.step('[e2e:quota] termina en quota_exhausted con Retry-After', async () => {
    const result = await launch('Agentes [e2e:quota]');
    expect(result.status).toBe('quota_exhausted');
    expect(result.retryAfterSeconds).toBe(42);
  });

  await test.step('[e2e:unavailable] y [e2e:failed] terminan en su estado', async () => {
    expect((await launch('Agentes [e2e:unavailable]')).status).toBe('provider_unavailable');
    expect((await launch('Agentes [e2e:failed]')).status).toBe('failed');
  });
});
