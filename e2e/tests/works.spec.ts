import { expect, Page, test } from '@playwright/test';

import type { components } from '@personal-blog/api-types';

import { openAdmin, run, toast } from './support';

type Work = components['schemas']['Work'];
type PublicWork = components['schemas']['PublicWork'];

// Con la sesión de admin compartida (admin-session.setup.ts): no gasta un login.
test.use({ storageState: run.adminSession });

/** Escribe en el editor de Markdown (Milkdown) como un usuario: es WYSIWYG. */
async function writeContent(page: Page, label: string, text: string) {
  await page.getByLabel(label).click();
  await page.keyboard.type(text);
}

// ADR-041, punto 13: crear un trabajo, publicarlo y verlo en la API pública.
// También comprueba que no se publica sin inglés y que despublicar lo saca.
test('trabajos: borrador, publicación en los dos idiomas, API pública y despublicación', async ({ page, request }) => {
  const slug = `e2e-trabajo-${Date.now()}`;
  const publicUrl = `${run.apiUrl}/api/v1/works/${slug}`;

  await test.step('abre «Trabajos» desde el menú', async () => {
    await openAdmin(page);
    await page.getByRole('navigation', { name: 'Principal' }).getByRole('link', { name: 'Trabajos' }).click();
    await expect(page.getByRole('heading', { level: 1, name: 'Trabajos' })).toBeVisible();
    await page.getByRole('link', { name: 'Nuevo trabajo' }).click();
    await expect(page).toHaveURL(/\/works\/new$/);
  });

  await test.step('guarda un borrador con el slug y el título en español', async () => {
    await page.getByLabel('Slug').fill(slug);
    await page.getByLabel('Título (Español)').fill('Trabajo de prueba');
    await page.getByLabel('Resumen (Español)').fill('Un trabajo creado por el E2E.');
    await writeContent(page, 'Descripción (Español)', 'Descripción en español.');
    const created = page.waitForResponse((response) => response.request().method() === 'POST' && response.ok());
    await page.getByRole('button', { name: 'Guardar borrador' }).click();

    const work = (await (await created).json()) as Work;
    expect(work.status).toBe('draft');
    await expect(toast(page, 'Borrador guardado.')).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`/works/${work.id}$`));
  });

  await test.step('un borrador no está en la API pública', async () => {
    expect((await request.get(publicUrl)).status()).toBe(404);
  });

  await test.step('no publica sin el inglés y dice qué falta', async () => {
    await page.getByRole('button', { name: 'Publicar' }).click();
    await expect(toast(page, 'Para publicar falta: título (inglés), resumen (inglés), descripción (inglés).')).toBeVisible();
    await expect(page.getByRole('tab', { name: /Inglés/ })).toHaveAttribute('aria-selected', 'true');
  });

  await test.step('completa el inglés y publica', async () => {
    await page.getByLabel('Título (Inglés)').fill('Test work');
    await page.getByLabel('Resumen (Inglés)').fill('A work created by the E2E.');
    await writeContent(page, 'Descripción (Inglés)', 'Description in English.');
    const saved = page.waitForResponse((response) => response.request().method() === 'PUT' && response.ok());
    await page.getByRole('button', { name: 'Publicar' }).click();

    expect(((await (await saved).json()) as Work).status).toBe('published');
    await expect(toast(page, 'Trabajo publicado.')).toBeVisible();
    await expect(page.getByLabel('Slug')).toHaveAttribute('readonly', '');
  });

  await test.step('está en la API pública, en los dos idiomas y sin datos internos', async () => {
    const response = await request.get(publicUrl);
    expect(response.status()).toBe(200);
    const work = (await response.json()) as PublicWork & Record<string, unknown>;
    expect(work.es.title).toBe('Trabajo de prueba');
    expect(work.en.title).toBe('Test work');
    expect(work.en.content).toContain('Description in English.');
    for (const internal of ['id', 'status', 'order', 'createdAt']) {
      expect(work).not.toHaveProperty(internal);
    }

    const list = await request.get(`${run.apiUrl}/api/v1/works`);
    expect(((await list.json()) as { items: { slug: string }[] }).items.map((item) => item.slug)).toContain(slug);
  });

  await test.step('aparece en la lista del admin', async () => {
    await page.getByRole('link', { name: 'Trabajos', exact: true }).first().click();
    await expect(page.getByRole('link', { name: 'Trabajo de prueba' })).toBeVisible();
    await page.getByRole('link', { name: 'Trabajo de prueba' }).click();
  });

  await test.step('al despublicar, sale de la API pública', async () => {
    const saved = page.waitForResponse((response) => response.request().method() === 'PUT' && response.ok());
    await page.getByRole('button', { name: 'Despublicar' }).click();
    expect(((await (await saved).json()) as Work).status).toBe('draft');
    await expect(toast(page, 'Trabajo despublicado: ahora es un borrador.')).toBeVisible();

    expect((await request.get(publicUrl)).status()).toBe(404);
  });
});
