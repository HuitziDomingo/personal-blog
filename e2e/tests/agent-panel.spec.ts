import { expect, Locator, Page, test } from '@playwright/test';

import { openAdmin, Post, run } from './support';

// La sesión de admin compartida (admin-session.setup.ts): sin login propio.
test.use({ storageState: run.adminSession });

// Panel «Agente editorial» del editor, de punta a punta (BLOG-198). La API de
// E2E usa el modelo con guion de internal/agent/e2efake (BLOG-207): sin
// marcador en el título termina en done con una sugerencia de cada tipo.
test('el panel del agente lanza, muestra la traza y aplica o descarta cada sugerencia', async ({ page }) => {
  const id = Date.now();
  // La etiqueta es la consulta de find_related_posts y el ancla del link.
  const tag = `editorial${id}`;
  const publishedSlug = `e2e-panel-publicado-${id}`;
  const sentence = `Un agente usa ${tag} para leer posts.`;
  let draftId = '';

  // Toda petición del navegador que guardaría, publicaría o generaría algo:
  // el panel nunca debe hacerlas. Lanzar el agente (POST agent-runs) no
  // escribe el post. Se escucha después de crear los posts de prueba.
  const writes: string[] = [];
  const recordWrites = () =>
    page.on('request', (request) => {
      const url = new URL(request.url());
      if (!url.pathname.startsWith('/api/v1/admin/posts')) return;
      if (request.method() === 'GET' || request.method() === 'OPTIONS' || url.pathname.endsWith('/agent-runs')) return;
      writes.push(`${request.method()} ${url.pathname}`);
    });

  const suggestion = (kind: string): Locator => page.locator(`[data-testid=agent-suggestion][data-kind=${kind}]`);
  const content = (p: Page) => p.getByRole('textbox', { name: 'Contenido' });

  await test.step('el admin publica un post relacionado y guarda un borrador', async () => {
    await openAdmin(page);
    const published = await page.request.post(`${run.apiUrl}/api/v1/admin/posts`, {
      data: { title: `Agentes ${id}`, slug: publishedSlug, tags: [tag], content: `# Agentes\n\nSobre ${tag}.\n`, status: 'published' },
    });
    expect(published.status()).toBe(201);
    const created = await page.request.post(`${run.apiUrl}/api/v1/admin/posts`, {
      data: {
        title: 'Un agente editorial',
        slug: `e2e-panel-borrador-${id}`,
        // Sin extracto, la API lo genera con la primera frase: el «antes» del
        // ajuste de estilo aparecería dos veces y, por la regla, no se aplica.
        excerpt: 'Un borrador para el panel del agente.',
        tags: [tag],
        content: `# Borrador\n\n${sentence} Luego propone cambios.\n`,
        status: 'draft',
      },
    });
    expect(created.status()).toBe(201);
    draftId = ((await created.json()) as Post).id;
    recordWrites();
  });

  await test.step('lanza el agente desde el editor y ve la espera', async () => {
    // El guion responde al instante: se retiene la respuesta para ver la espera.
    let release = () => {};
    const held = new Promise<void>((resolve) => (release = resolve));
    await page.route('**/agent-runs', async (route) => {
      if (route.request().method() !== 'POST') return route.fallback();
      await held;
      await route.fallback();
    });

    await page.goto(`/posts/${draftId}`);
    await expect(content(page)).toContainText(sentence);
    const panel = page.getByTestId('agent-panel');
    await panel.getByRole('button', { name: 'Revisar con el agente' }).click();
    await expect(panel.getByTestId('agent-waiting')).toContainText('El agente está revisando el borrador.');
    await expect(panel).toHaveAttribute('aria-busy', 'true');

    release();
    await page.unroute('**/agent-runs');
  });

  await test.step('al terminar muestra el estado, la traza y el consumo', async () => {
    await expect(page.getByTestId('agent-run')).toHaveAttribute('data-status', 'done');
    await expect(page.getByTestId('agent-outcome')).toContainText('Revisión terminada');
    await expect(page.getByTestId('agent-step')).not.toHaveCount(0);
    await expect(page.getByTestId('agent-trace')).toContainText('Herramienta find_related_posts');
    await expect(page.getByTestId('agent-trace')).toContainText('Herramienta review_style_seo');
    await expect(page.getByTestId('agent-usage')).toContainText('Vueltas del modelo');
    await expect(page.getByTestId('agent-suggestion')).toHaveCount(3);
  });

  await test.step('aplica el ajuste de estilo y el link interno: solo cambia el formulario', async () => {
    const style = suggestion('style_seo');
    await expect(style.getByTestId('agent-suggestion-diff')).toBeVisible();
    await style.getByRole('button', { name: 'Aplicar' }).click();
    await expect(style).toHaveAttribute('data-status', 'applied');
    // El resultado lo anuncia un toast (BLOG-229), no la región del panel.
    await expect(
      page.locator('section[aria-live="polite"] [data-sonner-toast]', { hasText: 'Sugerencia aplicada en el contenido, sin guardar.' }),
    ).toBeVisible();
    await expect(content(page)).toContainText(`Un agente usa ${tag} para leer posts, con un ejemplo concreto.`);

    const link = suggestion('internal_link');
    await expect(link.getByTestId('agent-suggestion-diff')).toContainText(`/blog/${publishedSlug}`);
    await link.getByRole('button', { name: 'Aplicar' }).click();
    await expect(link).toHaveAttribute('data-status', 'applied');
    await expect(content(page).locator(`a[href="/blog/${publishedSlug}"]`)).toHaveText(tag);

    // El formulario quedó con cambios sin guardar: salir pregunta.
    await page.getByRole('link', { name: 'Posts' }).first().click();
    await expect(page.getByRole('heading', { name: '¿Salir sin guardar?' })).toBeVisible();
    await page.getByRole('button', { name: 'Seguir editando' }).click();
    await expect(page).toHaveURL(new RegExp(`/posts/${draftId}$`));

    // Lo guardado sigue igual: nada se guardó.
    const stored = await page.request.get(`${run.apiUrl}/api/v1/admin/posts/${draftId}`);
    expect(((await stored.json()) as Post).content).toBe(`# Borrador\n\n${sentence} Luego propone cambios.\n`);
  });

  await test.step('la idea de portada abre el panel de portadas sin generar la imagen', async () => {
    await suggestion('cover_idea').getByRole('button', { name: 'Llevar al panel de portadas' }).click();
    await expect(suggestion('cover_idea')).toHaveAttribute('data-status', 'applied');
    const idea = page.getByTestId('cover-idea');
    await expect(idea).toBeFocused();
    await expect(idea.getByTestId('cover-idea-subject')).toHaveText('An isometric illustration of connected software agents exchanging documents');
    await expect(idea.getByTestId('cover-idea-alt')).toContainText('Ilustración de agentes conectados');
  });

  await test.step('en otra ejecución descarta una sugerencia', async () => {
    await page.getByRole('button', { name: 'Revisar con el agente' }).click();
    // La nueva ejecución reemplaza a la anterior: sus sugerencias están pendientes.
    await expect(suggestion('style_seo')).toHaveAttribute('data-status', 'pending');
    await suggestion('style_seo').getByRole('button', { name: 'Descartar' }).click();
    await expect(suggestion('style_seo')).toHaveAttribute('data-status', 'discarded');
    await expect(suggestion('style_seo').getByTestId('agent-suggestion-status')).toHaveText('Descartada');
    await expect(page.getByTestId('agent-suggestions-announcement')).toHaveText('Sugerencia descartada.');
  });

  await test.step('[e2e:quota] explica la cuota agotada con la espera de Retry-After', async () => {
    await page.getByLabel('Título', { exact: true }).fill('Un agente editorial [e2e:quota]');
    await page.getByRole('button', { name: 'Revisar con el agente' }).click();
    await expect(page.getByTestId('agent-run')).toHaveAttribute('data-status', 'quota_exhausted');
    const outcome = page.getByTestId('agent-outcome');
    await expect(outcome).toContainText('Se agotó la cuota de Gemini');
    await expect(outcome).toContainText('Gemini pidió esperar 42 segundos');
  });

  // Ni guardar, ni publicar, ni generar la portada en todo el recorrido.
  expect(writes).toEqual([]);
});
