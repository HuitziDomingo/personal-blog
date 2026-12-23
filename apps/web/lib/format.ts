/** Zona horaria del sitio: decide el día de cada fecha, visible o en metadatos. */
export const SITE_TIME_ZONE = 'America/Mexico_City';

const formats = new Map<string, Intl.DateTimeFormat>();

function dateFormat(locale: string): Intl.DateTimeFormat {
  let format = formats.get(locale);
  if (!format) {
    format = new Intl.DateTimeFormat(locale, { dateStyle: 'long', timeZone: SITE_TIME_ZONE });
    formats.set(locale, format);
  }

  return format;
}

/**
 * Fecha de publicación legible en el idioma de la página (ADR-024, punto 6),
 * o null si no hay. Por defecto, español de México.
 */
export function formatDate(iso: string | null | undefined, locale = 'es-MX'): string | null {
  return iso ? dateFormat(locale).format(new Date(iso)) : null;
}

const zonedFormat = new Intl.DateTimeFormat('en-US', {
  timeZone: SITE_TIME_ZONE,
  weekday: 'short',
  year: 'numeric',
  month: 'short',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
  hourCycle: 'h23',
  timeZoneName: 'longOffset',
});

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

function zonedParts(iso: string) {
  const parts = zonedFormat.formatToParts(new Date(iso));
  const part = (type: Intl.DateTimeFormatPartTypes) => parts.find((entry) => entry.type === type)?.value ?? '';

  return {
    weekday: part('weekday'),
    year: part('year'),
    month: part('month'),
    day: part('day'),
    time: `${part('hour')}:${part('minute')}:${part('second')}`,
    // «GMT-06:00» → «-06:00». Sale de Intl: México tuvo horario de verano hasta 2022.
    offset: part('timeZoneName').replace('GMT', ''),
  };
}

/** El mismo instante en ISO 8601 con el offset del sitio: `2026-12-20T22:30:00-06:00`. */
export function toSiteIso(iso: string): string {
  const { year, month, day, time, offset } = zonedParts(iso);

  return `${year}-${String(MONTHS.indexOf(month) + 1).padStart(2, '0')}-${day}T${time}${offset}`;
}

/** El mismo instante en RFC 822, el formato de RSS: `Sun, 20 Dec 2026 22:30:00 -0600`. */
export function toSiteRfc822(iso: string): string {
  const { weekday, year, month, day, time, offset } = zonedParts(iso);

  return `${weekday}, ${day} ${month} ${year} ${time} ${offset.replace(':', '')}`;
}
