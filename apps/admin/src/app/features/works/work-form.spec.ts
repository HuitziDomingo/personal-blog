import { TestBed } from '@angular/core/testing';
import { NonNullableFormBuilder } from '@angular/forms';

import { Work } from '../../core/api/api-types';
import {
  coverAltMissing,
  createLinkGroup,
  createWorkForm,
  formValueOf,
  isPublicUrl,
  isSlugEditable,
  missingForPublish,
  toWorkWrite,
  WorkFormValue,
} from './work-form';

function form() {
  return createWorkForm(TestBed.inject(NonNullableFormBuilder));
}

function value(overrides: Partial<WorkFormValue> = {}): WorkFormValue {
  const empty = { title: '', heading: '', summary: '', content: '' };
  return {
    slug: 'santo-sazon',
    client: '',
    role: '',
    dates: { startDate: '', endDate: '' },
    stack: '',
    links: [],
    cover: { url: '', altEs: '', altEn: '' },
    es: { ...empty, title: 'Santo Sazón' },
    en: { ...empty },
    ...overrides,
  };
}

const complete = { title: 'T', heading: '', summary: 'R', content: 'C' };

describe('isPublicUrl (ADR-041, punto 3)', () => {
  it.each([
    ['https://santosazon.mx', true],
    ['http://localhost:3000/x', true],
    ['http://127.0.0.1/x', true],
    ['http://example.com', false],
    ['mailto:yo@example.com', false],
    ['tel:+525500000000', false],
    ['javascript:alert(1)', false],
    ['https://user:pass@example.com', false],
    ['no es una url', false],
  ])('%s → %s', (url, expected) => {
    expect(isPublicUrl(url)).toBe(expected);
  });
});

describe('createWorkForm', () => {
  it('un borrador solo pide el slug y el título en español', () => {
    const f = form();
    expect(f.valid).toBe(false);

    f.patchValue({ slug: 'santo-sazon', es: { title: 'Santo Sazón' } });
    expect(f.valid).toBe(true);
  });

  it('rechaza un slug con mayúsculas y fechas fuera de formato u orden', () => {
    const f = form();
    f.patchValue({ slug: 'Santo Sazón', es: { title: 'x' } });
    expect(f.controls.slug.hasError('pattern')).toBe(true);

    f.patchValue({ dates: { startDate: '2026-13', endDate: '' } });
    expect(f.controls.dates.controls.startDate.hasError('pattern')).toBe(true);

    f.patchValue({ dates: { startDate: '2026-05', endDate: '2025-01' } });
    expect(f.controls.dates.hasError('datesOrder')).toBe(true);
  });

  it('un enlace pide texto y una URL https', () => {
    const link = createLinkGroup(TestBed.inject(NonNullableFormBuilder), 'Correo', 'mailto:yo@example.com');
    expect(link.controls.href.hasError('url')).toBe(true);

    link.patchValue({ href: 'https://example.com' });
    expect(link.valid).toBe(true);
  });
});

describe('toWorkWrite', () => {
  it('recorta, separa el stack y omite fechas y portada vacías', () => {
    expect(
      toWorkWrite(
        value({ client: '  Acme ', stack: 'Go, Angular ,', links: [{ label: ' Sitio ', href: ' https://acme.test ' }] }),
        'draft',
      ),
    ).toEqual({
      slug: 'santo-sazon',
      client: 'Acme',
      role: '',
      stack: ['Go', 'Angular'],
      links: [{ label: 'Sitio', href: 'https://acme.test' }],
      status: 'draft',
      es: { title: 'Santo Sazón', heading: '', summary: '', content: '' },
      en: { title: '', heading: '', summary: '', content: '' },
    });
  });

  it('manda las fechas y la portada con su alt en inglés solo si lo hay', () => {
    const write = toWorkWrite(
      value({ dates: { startDate: '2025-01', endDate: '' }, cover: { url: 'https://s.test/a.jpg', altEs: 'Una casa', altEn: '' } }),
      'draft',
    );
    expect(write.startDate).toBe('2025-01');
    expect('endDate' in write).toBe(false);
    expect(write.cover).toEqual({ url: 'https://s.test/a.jpg', alt: { es: 'Una casa' } });
  });
});

describe('missingForPublish', () => {
  it('pide título, resumen y descripción en los dos idiomas', () => {
    expect(missingForPublish(value()).map((field) => field.path)).toEqual([
      'es.summary',
      'es.content',
      'en.title',
      'en.summary',
      'en.content',
    ]);
    expect(missingForPublish(value({ es: complete, en: complete }))).toEqual([]);
  });

  it('con portada, pide su alt en los dos idiomas', () => {
    const v = value({ es: complete, en: complete, cover: { url: 'https://s.test/a.jpg', altEs: 'Casa', altEn: '' } });
    expect(missingForPublish(v).map((field) => field.label)).toEqual(['texto alternativo de la portada (inglés)']);
    expect(coverAltMissing(v)).toBe(false);
    expect(coverAltMissing({ ...v, cover: { ...v.cover, altEs: '' } })).toBe(true);
  });
});

describe('formValueOf e isSlugEditable', () => {
  const work: Work = {
    id: 'w1',
    slug: 'santo-sazon',
    client: 'Acme',
    role: 'Tech lead',
    startDate: '2025-01',
    stack: ['go', 'angular'],
    links: [],
    cover: { url: 'https://s.test/a.jpg', alt: { es: 'Casa' } },
    status: 'published',
    order: 0,
    publishedAt: '2026-12-20T10:00:00.000Z',
    createdAt: '2026-12-20T10:00:00.000Z',
    updatedAt: '2026-12-20T10:00:00.000Z',
    es: complete,
    en: complete,
  };

  it('pasa el trabajo al formulario', () => {
    expect(formValueOf(work)).toEqual({
      slug: 'santo-sazon',
      client: 'Acme',
      role: 'Tech lead',
      dates: { startDate: '2025-01', endDate: '' },
      stack: 'go, angular',
      cover: { url: 'https://s.test/a.jpg', altEs: 'Casa', altEn: '' },
      es: complete,
      en: complete,
    });
  });

  it('el slug se edita hasta la primera publicación', () => {
    expect(isSlugEditable(null)).toBe(true);
    expect(isSlugEditable({ ...work, publishedAt: null, status: 'draft' })).toBe(true);
    // Despublicado: ya se publicó una vez, su URL existió.
    expect(isSlugEditable({ ...work, status: 'draft' })).toBe(false);
  });
});
