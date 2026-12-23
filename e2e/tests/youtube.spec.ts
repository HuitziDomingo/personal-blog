import { expect, test } from '@playwright/test';

import { openAdmin, Post, run } from './support';

// La sesión de admin compartida (admin-session.setup.ts): sin login propio.
test.use({ storageState: run.adminSession });

const webUrl = process.env['E2E_WEB_URL'];
const ID = 'dQw4w9WgXcQ';

// Videos de YouTube (ADR-042, punto 20): un post con un video muestra la
// miniatura, sin iframe ni nada de YouTube; al hacer clic aparece el
// reproductor de youtube-nocookie.com. La red a YouTube se intercepta: el test
// no depende de ella y comprueba qué se pidió.
test('video de YouTube: miniatura y reproductor al hacer clic', async ({ page, browser }) => {
  test.skip(!webUrl, 'Falta E2E_WEB_URL: corre los E2E con make e2e');
  test.setTimeout(120_000);

  const slug = `e2e-youtube-${Date.now()}`;
  let postId = '';

  await test.step('el admin publica un post con un video', async () => {
    await openAdmin(page);
    const created = await page.request.post(`${run.apiUrl}/api/v1/admin/posts`, {
      data: {
        title: `Video ${slug}`,
        slug,
        content: `# Hola\n\nUn post con video.\n\n[Cómo orquesto agentes](https://www.youtube.com/watch?v=${ID})\n`,
        status: 'published',
      },
    });
    expect(created.status()).toBe(201);
    postId = ((await created.json()) as Post).id;
  });

  const reader = await (await browser.newContext()).newPage();
  const youtube: string[] = [];
  // Una miniatura de 1 px y un reproductor vacío en lugar de los reales.
  await reader.route('https://i.ytimg.com/**', async (route) => {
    youtube.push(route.request().url());
    await route.fulfill({
      contentType: 'image/gif',
      body: Buffer.from('R0lGODlhAQABAAAAACw=', 'base64'),
    });
  });
  await reader.route(/^https:\/\/(www\.)?youtube(-nocookie)?\.com\//, async (route) => {
    youtube.push(route.request().url());
    await route.fulfill({ contentType: 'text/html', body: '<!doctype html><title>player</title>' });
  });

  await test.step('la web muestra la miniatura, sin iframe', async () => {
    await reader.goto(`${webUrl}/blog/${slug}`);

    const link = reader.getByRole('link', { name: 'Cómo orquesto agentes' });
    await expect(link).toHaveAttribute('href', `https://www.youtube.com/watch?v=${ID}`);
    await expect(reader.locator('.youtube-embed-thumbnail')).toHaveAttribute('src', `https://i.ytimg.com/vi/${ID}/hqdefault.jpg`);
    await expect(reader.locator('iframe')).toHaveCount(0);
    expect(youtube.filter((url) => !url.startsWith('https://i.ytimg.com/'))).toEqual([]);
  });

  await test.step('al hacer clic, carga el reproductor de youtube-nocookie.com', async () => {
    await reader.getByRole('link', { name: 'Cómo orquesto agentes' }).click();

    const iframe = reader.locator('figure.youtube-embed iframe');
    await expect(iframe).toHaveAttribute('src', `https://www.youtube-nocookie.com/embed/${ID}?autoplay=1`);
    await expect(iframe).toHaveAttribute('title', 'Cómo orquesto agentes');
    // La página no navegó a YouTube.
    expect(reader.url()).toBe(`${webUrl}/blog/${slug}`);
    await expect.poll(() => youtube).toContain(`https://www.youtube-nocookie.com/embed/${ID}?autoplay=1`);
  });

  await reader.context().close();
  const archived = await page.request.delete(`${run.apiUrl}/api/v1/admin/posts/${postId}`);
  expect(archived.ok()).toBe(true);
});
