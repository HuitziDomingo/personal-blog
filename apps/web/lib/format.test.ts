import { describe, expect, it } from 'vitest';

import { formatDate, toSiteIso, toSiteRfc822 } from './format';

// 22:30 del 20 de diciembre en Ciudad de México; en UTC ya es 21.
const NIGHT = '2026-12-21T04:30:00Z';

describe('site time zone', () => {
  it('gives the same day in the visible date, ISO and RSS for a post published at night', () => {
    expect(formatDate(NIGHT)).toBe('20 de diciembre de 2026');
    expect(toSiteIso(NIGHT)).toBe('2026-12-20T22:30:00-06:00');
    expect(toSiteRfc822(NIGHT)).toBe('Sun, 20 Dec 2026 22:30:00 -0600');
  });

  it('keeps the instant', () => {
    expect(Date.parse(toSiteIso(NIGHT))).toBe(Date.parse(NIGHT));
    expect(Date.parse(toSiteRfc822(NIGHT))).toBe(Date.parse(NIGHT));
  });

  it('writes midnight as 00, not 24', () => {
    expect(toSiteIso('2026-01-05T06:00:00.123Z')).toBe('2026-01-05T00:00:00-06:00');
  });

  it('uses the daylight saving offset that Mexico had until 2022', () => {
    expect(toSiteIso('2022-07-01T04:30:00Z')).toBe('2022-06-30T23:30:00-05:00');
  });
});
