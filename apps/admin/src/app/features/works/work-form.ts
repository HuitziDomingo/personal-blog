import { AbstractControl, NonNullableFormBuilder, ValidationErrors, ValidatorFn, Validators } from '@angular/forms';

import { Work, WorkLocaleWrite, WorkStatus, WorkWrite } from '../../core/api/api-types';
import { listValidator, notBlank, SLUG_PATTERN, splitList } from '../posts/post-form';

/**
 * Límites de `WorkWrite` y sus esquemas en docs/api/openapi.yaml (ADR-041). El
 * validador de la API los aplica igual; aquí se adelantan para avisar en el campo.
 */
export const WORK_LIMITS = {
  slug: 80,
  client: 120,
  role: 120,
  stack: 20,
  stackItem: 50,
  links: 5,
  linkLabel: 80,
  url: 2048,
  coverAlt: 250,
  title: 200,
  heading: 200,
  summary: 300,
  content: 50000,
} as const;

/** El `pattern` de `YearMonth` en el contrato. */
export const YEAR_MONTH_PATTERN = /^[0-9]{4}-(0[1-9]|1[0-2])$/;

export type WorkLanguage = 'es' | 'en';
export const WORK_LANGUAGES: readonly WorkLanguage[] = ['es', 'en'];
export const WORK_LANGUAGE_LABELS: Readonly<Record<WorkLanguage, string>> = { es: 'Español', en: 'Inglés' };

/**
 * Enlace público: `https:`, o `http:` solo en localhost (ADR-041, punto 3).
 * Rechaza `mailto:`, `tel:`, `javascript:` y las URLs con usuario.
 */
export function isPublicUrl(value: string): boolean {
  let url: URL;
  try {
    url = new URL(value);
  } catch {
    return false;
  }
  if (url.username !== '' || url.password !== '' || url.hostname === '') {
    return false;
  }
  if (url.protocol === 'https:') {
    return true;
  }
  return url.protocol === 'http:' && (url.hostname === 'localhost' || url.hostname === '127.0.0.1');
}

export const publicUrl: ValidatorFn = (control: AbstractControl<string>) => {
  const value = control.value.trim();
  return value === '' || isPublicUrl(value) ? null : { url: true };
};

/** Las dos fechas en orden: el fin no puede ser anterior al inicio. */
export const datesInOrder: ValidatorFn = (group: AbstractControl): ValidationErrors | null => {
  const { startDate, endDate } = group.value as { startDate: string; endDate: string };
  return startDate && endDate && endDate < startDate ? { datesOrder: true } : null;
};

function localeGroup(fb: NonNullableFormBuilder, language: WorkLanguage) {
  return fb.group({
    // Para un borrador basta el título en español (ADR-041, punto 3).
    title: ['', language === 'es' ? [notBlank, Validators.maxLength(WORK_LIMITS.title)] : Validators.maxLength(WORK_LIMITS.title)],
    heading: ['', Validators.maxLength(WORK_LIMITS.heading)],
    summary: ['', Validators.maxLength(WORK_LIMITS.summary)],
    content: ['', Validators.maxLength(WORK_LIMITS.content)],
  });
}

export function createLinkGroup(fb: NonNullableFormBuilder, label = '', href = '') {
  return fb.group({
    label: [label, [notBlank, Validators.maxLength(WORK_LIMITS.linkLabel)]],
    href: [href, [notBlank, publicUrl, Validators.maxLength(WORK_LIMITS.url)]],
  });
}

export function createWorkForm(fb: NonNullableFormBuilder) {
  return fb.group({
    slug: ['', [notBlank, Validators.maxLength(WORK_LIMITS.slug), Validators.pattern(SLUG_PATTERN)]],
    client: ['', Validators.maxLength(WORK_LIMITS.client)],
    role: ['', Validators.maxLength(WORK_LIMITS.role)],
    dates: fb.group(
      {
        startDate: ['', Validators.pattern(YEAR_MONTH_PATTERN)],
        endDate: ['', Validators.pattern(YEAR_MONTH_PATTERN)],
      },
      { validators: datesInOrder },
    ),
    stack: ['', listValidator(WORK_LIMITS.stack, WORK_LIMITS.stackItem)],
    links: fb.array([] as ReturnType<typeof createLinkGroup>[]),
    cover: fb.group({
      url: ['', [publicUrl, Validators.maxLength(WORK_LIMITS.url)]],
      altEs: ['', Validators.maxLength(WORK_LIMITS.coverAlt)],
      altEn: ['', Validators.maxLength(WORK_LIMITS.coverAlt)],
    }),
    es: localeGroup(fb, 'es'),
    en: localeGroup(fb, 'en'),
  });
}

export type WorkForm = ReturnType<typeof createWorkForm>;
export type WorkFormValue = ReturnType<WorkForm['getRawValue']>;

/** Valores del formulario para un trabajo guardado. Los enlaces los pone `setLinks`. */
export function formValueOf(work: Work): Omit<WorkFormValue, 'links'> {
  return {
    slug: work.slug,
    client: work.client,
    role: work.role,
    dates: { startDate: work.startDate ?? '', endDate: work.endDate ?? '' },
    stack: work.stack.join(', '),
    cover: {
      url: work.cover?.url ?? '',
      altEs: work.cover?.alt.es ?? '',
      altEn: work.cover?.alt.en ?? '',
    },
    es: { ...work.es },
    en: { ...work.en },
  };
}

function localeWrite(value: WorkFormValue['es']): WorkLocaleWrite {
  return {
    title: value.title.trim(),
    heading: value.heading.trim(),
    summary: value.summary.trim(),
    content: value.content,
  };
}

/**
 * Cuerpo de `POST` o `PUT`. Las fechas y la portada vacías se omiten: una fecha
 * vacía no cumple `YearMonth` y la portada exige su URL y su alt en español.
 */
export function toWorkWrite(value: WorkFormValue, status: WorkStatus): WorkWrite {
  const write: WorkWrite = {
    slug: value.slug.trim(),
    client: value.client.trim(),
    role: value.role.trim(),
    stack: splitList(value.stack),
    links: value.links.map((link) => ({ label: link.label.trim(), href: link.href.trim() })),
    status,
    es: localeWrite(value.es),
    en: localeWrite(value.en),
  };

  if (value.dates.startDate) write.startDate = value.dates.startDate;
  if (value.dates.endDate) write.endDate = value.dates.endDate;

  const coverUrl = value.cover.url.trim();
  if (coverUrl) {
    const altEn = value.cover.altEn.trim();
    write.cover = { url: coverUrl, alt: { es: value.cover.altEs.trim(), ...(altEn ? { en: altEn } : {}) } };
  }

  return write;
}

/** Un campo que falta para publicar: el control y cómo se nombra en el aviso. */
export interface MissingField {
  readonly path: string;
  readonly label: string;
}

const LOCALE_REQUIRED: readonly { key: 'title' | 'summary' | 'content'; label: string }[] = [
  { key: 'title', label: 'título' },
  { key: 'summary', label: 'resumen' },
  { key: 'content', label: 'descripción' },
];

/**
 * Lo que falta para publicar (ADR-041, punto 3): título, resumen y descripción
 * en los dos idiomas y, si hay portada, su alt en los dos. La API lo vuelve a
 * comprobar; aquí se adelanta para señalar el campo.
 */
export function missingForPublish(value: WorkFormValue): MissingField[] {
  const missing: MissingField[] = [];
  for (const language of WORK_LANGUAGES) {
    for (const { key, label } of LOCALE_REQUIRED) {
      if (value[language][key].trim() === '') {
        missing.push({ path: `${language}.${key}`, label: `${label} (${WORK_LANGUAGE_LABELS[language].toLowerCase()})` });
      }
    }
  }
  if (value.cover.url.trim() !== '') {
    if (value.cover.altEs.trim() === '') missing.push({ path: 'cover.altEs', label: 'texto alternativo de la portada (español)' });
    if (value.cover.altEn.trim() === '') missing.push({ path: 'cover.altEn', label: 'texto alternativo de la portada (inglés)' });
  }
  return missing;
}

/** El alt en español de la portada es obligatorio aunque sea un borrador (contrato: `WorkCoverAlt.es`). */
export function coverAltMissing(value: WorkFormValue): boolean {
  return value.cover.url.trim() !== '' && value.cover.altEs.trim() === '';
}

/** El slug solo cambia mientras el trabajo no se ha publicado nunca (ADR-041, punto 7). */
export function isSlugEditable(work: Work | null): boolean {
  return work === null || work.publishedAt === null;
}
