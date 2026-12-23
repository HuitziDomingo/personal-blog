import { expect, test } from '@playwright/test';

import { Post, run } from './support';

// La sesión de admin compartida (admin-session.setup.ts): sin login propio.
test.use({ storageState: run.adminSession });

const webUrl = process.env['E2E_WEB_URL'];

// Lightbox de las imágenes de un post (BLOG-254), con imágenes de la propia web.
test('lightbox: abre con teclado, pasa de imagen, cierra y respeta los enlaces', async ({ page, browser }) => {
  test.skip(!webUrl, 'Falta E2E_WEB_URL: corre los E2E con make e2e');
  test.setTimeout(120_000);

  const slug = `e2e-lightbox-${Date.now()}`;
  const created = await page.request.post(`${run.apiUrl}/api/v1/admin/posts`, {
    data: {
      title: `Imágenes ${slug}`,
      slug,
      content: [
        'Un post con imágenes.',
        '![Carpetas del proyecto](/img/blog/srcdir.webp)',
        '![Archivo de configuración](/img/blog/conf1.webp)',
        '[![Imagen con enlace](/img/blog/init.webp)](/blog)',
      ].join('\n\n'),
      status: 'published',
    },
  });
  expect(created.status()).toBe(201);
  const postId = ((await created.json()) as Post).id;

  const reader = await (await browser.newContext()).newPage();
  const dialog = reader.getByRole('dialog', { name: 'Imagen ampliada' });
  const first = reader.getByRole('button', { name: 'Ampliar imagen: Carpetas del proyecto' });

  await test.step('Enter abre la imagen, con su texto alternativo como pie', async () => {
    await reader.goto(`${webUrl}/blog/${slug}`, { waitUntil: 'networkidle' });
    await expect(dialog).toHaveCount(0);
    await first.focus();
    await reader.keyboard.press('Enter');

    await expect(dialog.getByRole('img', { name: 'Carpetas del proyecto' })).toBeVisible();
    await expect(dialog.getByRole('figure')).toContainText('Carpetas del proyecto');
    await expect(dialog.getByRole('button', { name: 'Cerrar' })).toBeFocused();
  });

  await test.step('las flechas pasan de imagen, sin contar la que tiene enlace', async () => {
    await reader.keyboard.press('ArrowRight');
    await expect(dialog.getByRole('img', { name: 'Archivo de configuración' })).toBeVisible();
    await expect(dialog).toContainText('2 de 2');
    await reader.keyboard.press('ArrowRight');
    await expect(dialog.getByRole('img', { name: 'Carpetas del proyecto' })).toBeVisible();
  });

  await test.step('Esc, clic fuera y «Cerrar» lo cierran, y el foco vuelve a la imagen', async () => {
    await reader.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);
    await expect(first).toBeFocused();

    await first.click();
    await dialog.click({ position: { x: 300, y: 20 } });
    await expect(dialog).toHaveCount(0);

    await first.click();
    await dialog.getByRole('button', { name: 'Cerrar' }).click();
    await expect(dialog).toHaveCount(0);
    await expect(first).toBeFocused();
  });

  await test.step('una imagen con enlace sigue siendo un enlace', async () => {
    await reader.getByRole('link', { name: 'Imagen con enlace' }).click();
    await expect(reader).toHaveURL(`${webUrl}/blog`);
    await expect(reader.locator('[data-lightbox]')).toHaveCount(0);
  });

  await reader.context().close();
  const archived = await page.request.delete(`${run.apiUrl}/api/v1/admin/posts/${postId}`);
  expect(archived.ok()).toBe(true);
});
