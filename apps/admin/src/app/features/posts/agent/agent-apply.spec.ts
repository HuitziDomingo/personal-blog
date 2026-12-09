import { renderMarkdown } from '@personal-blog/markdown';

import { AgentSuggestion } from '../../../core/api/api-types';
import { escapeLinkText, occurrences, planInternalLink, planStyleSeo, planSuggestion, postPath } from './agent-apply';

const fields = (overrides: Partial<{ title: string; excerpt: string; content: string }> = {}) => ({
  title: 'Notas sueltas',
  excerpt: 'Un extracto.',
  content: '# Notas\n\nHablo de agentes de IA y de Go.',
  ...overrides,
});

const style = (before: string, after: string): AgentSuggestion => ({ kind: 'style_seo', reason: 'r', before, after });
const link = (anchorText: string, slug = 'agentes-ia'): AgentSuggestion => ({ kind: 'internal_link', reason: 'r', slug, anchorText });

describe('occurrences', () => {
  it('cuenta sin solapes', () => {
    expect(occurrences('aaaa', 'aa')).toBe(2);
    expect(occurrences('abc', 'x')).toBe(0);
    expect(occurrences('abc', '')).toBe(0);
  });
});

describe('planStyleSeo', () => {
  it('reemplaza en el campo donde está: el título', () => {
    expect(planStyleSeo(style('Notas sueltas', 'Cómo orquesto agentes'), fields())).toEqual({
      ok: true,
      edit: { field: 'title', value: 'Cómo orquesto agentes' },
      before: 'Notas sueltas',
      after: 'Cómo orquesto agentes',
    });
  });

  it('reemplaza en el contenido, solo ese tramo', () => {
    const plan = planStyleSeo(style('Hablo de', 'Escribo sobre'), fields());
    expect(plan).toMatchObject({ ok: true, edit: { field: 'content', value: '# Notas\n\nEscribo sobre agentes de IA y de Go.' } });
  });

  it('inserta el después tal cual, aunque traiga patrones de replace ($&)', () => {
    const plan = planStyleSeo(style('Hablo de', 'Cuesta $& y $1'), fields());
    expect(plan).toMatchObject({ ok: true, edit: { value: '# Notas\n\nCuesta $& y $1 agentes de IA y de Go.' } });
  });

  it('no aplica si el antes ya no está', () => {
    const plan = planStyleSeo(style('Texto viejo', 'Texto nuevo'), fields());
    expect(plan.ok).toBe(false);
    expect(!plan.ok && plan.reason).toContain('ya no está');
  });

  it('no aplica si el antes aparece más de una vez, aunque sea en campos distintos', () => {
    const plan = planStyleSeo(style('Notas', 'Apuntes'), fields());
    expect(plan.ok).toBe(false);
    expect(!plan.ok && plan.reason).toContain('aparece 2 veces (en el título y el contenido)');
  });

  it('no aplica si el campo pasaría de su máximo', () => {
    const plan = planStyleSeo(style('Notas sueltas', 'x'.repeat(201)), fields());
    expect(plan.ok).toBe(false);
    expect(!plan.ok && plan.reason).toContain('máximo de 200');
  });
});

describe('planInternalLink', () => {
  it('enlaza la primera aparición a /blog/<slug> y el diff es solo la línea', () => {
    const plan = planInternalLink(link('agentes de IA'), fields({ content: 'Intro.\n\nSobre agentes de IA hoy.\n\nY agentes de IA mañana.' }));
    expect(plan).toEqual({
      ok: true,
      edit: { field: 'content', value: 'Intro.\n\nSobre [agentes de IA](/blog/agentes-ia) hoy.\n\nY agentes de IA mañana.' },
      before: 'Sobre agentes de IA hoy.',
      after: 'Sobre [agentes de IA](/blog/agentes-ia) hoy.',
    });
  });

  it('no aplica si el texto ya no está', () => {
    const plan = planInternalLink(link('no está'), fields());
    expect(plan.ok).toBe(false);
    expect(!plan.ok && plan.reason).toContain('ya no está en el contenido');
  });

  it('no enlaza dentro de código ni de otro link', () => {
    expect(planInternalLink(link('agentes'), fields({ content: 'Usa `agentes` aquí.' })).ok).toBe(false);
    expect(planInternalLink(link('agentes'), fields({ content: '```\nagentes\n```\n\nagentes' })).ok).toBe(false);
    expect(planInternalLink(link('agentes'), fields({ content: 'Lee [los agentes](/x).' })).ok).toBe(false);
  });

  it('escapa los corchetes del texto y el resultado se ve igual en la web', () => {
    const plan = planInternalLink(link('el array [0]'), fields({ content: 'Mira el array [0] aquí.' }));
    expect(plan).toMatchObject({ ok: true, edit: { value: 'Mira [el array \\[0\\]](/blog/agentes-ia) aquí.' } });
    const html = renderMarkdown(plan.ok ? plan.edit.value : '');
    expect(html).toContain('<a href="/blog/agentes-ia"');
    expect(html).toContain('>el array [0]</a>');
  });

  it('un texto con HTML queda como texto: el render del blog lo sanitiza', () => {
    const plan = planInternalLink(link('<img src=x onerror=alert(1)>'), fields({ content: 'Ojo: <img src=x onerror=alert(1)> aquí.' }));
    expect(plan.ok).toBe(true);
    const html = renderMarkdown(plan.ok ? plan.edit.value : '');
    expect(html).not.toContain('onerror');
  });
});

describe('escapeLinkText', () => {
  it('escapa corchetes sin escapar y una barra final', () => {
    expect(escapeLinkText('a [b] c')).toBe('a \\[b\\] c');
    expect(escapeLinkText('ya \\[escapado')).toBe('ya \\[escapado');
    expect(escapeLinkText('fin\\')).toBe('fin\\\\');
    expect(escapeLinkText('[[x]]')).toBe('\\[\\[x\\]\\]');
  });
});

describe('postPath y planSuggestion', () => {
  it('la ruta del post en la web', () => {
    expect(postPath('agentes-ia')).toBe('/blog/agentes-ia');
  });

  it('la idea de portada no cambia el formulario', () => {
    expect(planSuggestion({ kind: 'cover_idea', reason: 'r', subject: 's', alt: 'a' }, fields())).toBeNull();
  });
});
