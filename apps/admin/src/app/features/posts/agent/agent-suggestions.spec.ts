import { Component, signal } from '@angular/core';
import { fireEvent, render, screen, within } from '@testing-library/angular';

import { AgentSuggestion } from '../../../core/api/api-types';
import { FakeNotifier, provideFakeNotifier } from '../../../core/feedback/notifier';
import { AgentCoverIdea, AgentEdit, AgentFields } from './agent-apply';
import { AgentSuggestions } from './agent-suggestions';

const SUGGESTIONS: AgentSuggestion[] = [
  { kind: 'style_seo', reason: 'Título más concreto.', before: 'Notas sueltas', after: 'Cómo orquesto agentes en Go' },
  { kind: 'internal_link', reason: 'Habla de lo mismo.', slug: 'agentes-ia', anchorText: 'agentes de IA' },
  { kind: 'cover_idea', reason: 'El post no tiene portada.', subject: 'Robots que se pasan notas', alt: 'Dos robots se pasan una nota.' },
];

/** Anfitrión que hace de editor: aplica los cambios en sus signals, como el formulario. */
@Component({
  imports: [AgentSuggestions],
  template: `<app-agent-suggestions
    runId="r1"
    [suggestions]="suggestions()"
    [fields]="fields()"
    [disabled]="saving()"
    (applyEdit)="apply($event)"
    (coverIdea)="ideas.push($event)"
  />`,
})
class Host {
  readonly suggestions = signal<AgentSuggestion[]>(SUGGESTIONS);
  readonly fields = signal<AgentFields>({
    title: 'Notas sueltas',
    excerpt: 'Un extracto.',
    content: '# Notas\n\nHablo de agentes de IA y de Go.',
  });
  readonly saving = signal(false);
  readonly edits: AgentEdit[] = [];
  readonly ideas: AgentCoverIdea[] = [];

  apply(edit: AgentEdit): void {
    this.edits.push(edit);
    this.fields.update((current) => ({ ...current, [edit.field]: edit.value }));
  }
}

// Los avisos de la prueba en curso (BLOG-229).
let notifier = new FakeNotifier();

async function renderSuggestions(setup: (host: Host) => void = () => undefined) {
  notifier = new FakeNotifier();
  const result = await render(Host, { providers: [provideFakeNotifier(notifier)] });
  const host = result.fixture.componentInstance;
  setup(host);
  result.fixture.detectChanges();
  await result.fixture.whenStable();
  return { ...result, host };
}

const item = (kind: AgentSuggestion['kind']) =>
  screen.getAllByTestId('agent-suggestion').find((element) => element.dataset['kind'] === kind)!;
const announcement = () => screen.getByTestId('agent-suggestions-announcement').textContent ?? '';

describe('AgentSuggestions', () => {
  it('cada sugerencia muestra su motivo, su diff y sus botones', async () => {
    await renderSuggestions();

    const style = item('style_seo');
    expect(within(style).getByText('Título más concreto.')).toBeTruthy();
    expect(within(style).getByText('Cambia el título.')).toBeTruthy();
    const diff = within(style).getByTestId('agent-suggestion-diff');
    expect(diff.querySelector('del')?.textContent).toContain('Notas sueltas');
    expect(diff.querySelector('ins')?.textContent).toContain('Cómo orquesto agentes en Go');
    expect(within(style).getByTestId('agent-suggestion-diff-summary').textContent).toContain('1 cambio');

    const link = item('internal_link');
    expect(within(link).getByText('/blog/agentes-ia')).toBeTruthy();
    // El link solo agrega: los corchetes y la ruta, sin quitar nada.
    const linkDiff = within(link).getByTestId('agent-suggestion-diff');
    expect(linkDiff.querySelector('del')).toBeNull();
    expect(linkDiff.textContent).toContain('/blog/agentes-ia');
    expect(linkDiff.textContent).toContain('agentes de IA');

    expect(within(item('cover_idea')).getByRole('button', { name: 'Llevar al panel de portadas' })).toBeTruthy();
    expect(within(style).getByRole('button', { name: 'Aplicar' })).toBeTruthy();
    expect(within(style).getByRole('button', { name: 'Descartar' })).toBeTruthy();
  });

  it('aplicar un ajuste de estilo cambia solo ese campo y lo anuncia', async () => {
    const { host } = await renderSuggestions();

    await fireEvent.click(within(item('style_seo')).getByRole('button', { name: 'Aplicar' }));

    expect(host.edits).toEqual([{ field: 'title', value: 'Cómo orquesto agentes en Go' }]);
    const style = item('style_seo');
    expect(style.dataset['status']).toBe('applied');
    expect(within(style).getByTestId('agent-suggestion-status').textContent?.trim()).toBe('Aplicada');
    expect(within(style).getByTestId('agent-suggestion-message').textContent).toContain('Todavía no se guardó');
    expect(within(style).queryByRole('button', { name: 'Aplicar' })).toBeNull();
    // El diff de lo aplicado sigue a la vista.
    expect(within(style).getByTestId('agent-suggestion-diff')).toBeTruthy();
    expect(notifier.messages('success')).toEqual(['Sugerencia aplicada en el título, sin guardar.']);
    expect(announcement()).toBe('');
    // Las otras siguen pendientes.
    expect(item('internal_link').dataset['status']).toBe('pending');
  });

  it('descartar no cambia nada y lo anuncia', async () => {
    const { host } = await renderSuggestions();

    await fireEvent.click(within(item('internal_link')).getByRole('button', { name: 'Descartar' }));

    expect(host.edits).toEqual([]);
    expect(item('internal_link').dataset['status']).toBe('discarded');
    expect(within(item('internal_link')).getByTestId('agent-suggestion-status').textContent?.trim()).toBe('Descartada');
    expect(announcement()).toBe('Sugerencia descartada.');
  });

  it('si el antes ya no está (León editó después), no aplica y lo explica', async () => {
    const { host, fixture } = await renderSuggestions();
    host.fields.update((current) => ({ ...current, title: 'Otro título' }));
    fixture.detectChanges();

    await fireEvent.click(within(item('style_seo')).getByRole('button', { name: 'Aplicar' }));

    expect(host.edits).toEqual([]);
    const style = item('style_seo');
    expect(style.dataset['status']).toBe('pending');
    expect(within(style).getByTestId('agent-suggestion-message').textContent).toContain('ya no está');
    expect(announcement()).toContain('No se aplicó.');
    // Se puede descartar igual.
    expect(within(style).getByRole('button', { name: 'Descartar' })).toBeTruthy();
  });

  it('si el antes aparece más de una vez, no aplica y lo explica', async () => {
    const { host } = await renderSuggestions((h) =>
      h.fields.update((current) => ({ ...current, content: 'Notas sueltas y más Notas sueltas.' })),
    );

    await fireEvent.click(within(item('style_seo')).getByRole('button', { name: 'Aplicar' }));

    expect(host.edits).toEqual([]);
    expect(within(item('style_seo')).getByTestId('agent-suggestion-message').textContent).toContain('aparece 3 veces');
  });

  it('aplicar un link enlaza la primera aparición en el contenido', async () => {
    const { host } = await renderSuggestions();

    await fireEvent.click(within(item('internal_link')).getByRole('button', { name: 'Aplicar' }));

    expect(host.edits).toEqual([{ field: 'content', value: '# Notas\n\nHablo de [agentes de IA](/blog/agentes-ia) y de Go.' }]);
    expect(item('internal_link').dataset['status']).toBe('applied');
    expect(notifier.messages('success')).toEqual(['Sugerencia aplicada en el contenido, sin guardar.']);
    expect(announcement()).toBe('');
  });

  it('si el texto del link ya no está, no aplica, no muestra diff y lo explica', async () => {
    const { host } = await renderSuggestions((h) => h.fields.update((current) => ({ ...current, content: 'Otro texto.' })));

    const link = item('internal_link');
    expect(within(link).queryByTestId('agent-suggestion-diff')).toBeNull();
    await fireEvent.click(within(link).getByRole('button', { name: 'Aplicar' }));

    expect(host.edits).toEqual([]);
    expect(within(item('internal_link')).getByTestId('agent-suggestion-message').textContent).toContain('ya no está en el contenido');
  });

  it('la idea de portada se lleva al panel de portadas, sin cambiar el formulario', async () => {
    const { host } = await renderSuggestions();

    await fireEvent.click(within(item('cover_idea')).getByRole('button', { name: 'Llevar al panel de portadas' }));

    expect(host.ideas).toEqual([{ subject: 'Robots que se pasan notas', alt: 'Dos robots se pasan una nota.' }]);
    expect(host.edits).toEqual([]);
    expect(within(item('cover_idea')).getByTestId('agent-suggestion-status').textContent?.trim()).toBe('En el panel de portadas');
    expect(notifier.messages('success')).toEqual(['Idea de portada llevada al panel de portadas.']);
    expect(announcement()).toBe('');
  });

  it('descartar la idea de portada no la lleva al panel', async () => {
    const { host } = await renderSuggestions();

    await fireEvent.click(within(item('cover_idea')).getByRole('button', { name: 'Descartar' }));

    expect(host.ideas).toEqual([]);
    expect(item('cover_idea').dataset['status']).toBe('discarded');
  });

  it('mientras el editor guarda, los botones están deshabilitados', async () => {
    await renderSuggestions((h) => h.saving.set(true));

    for (const button of within(item('style_seo')).getAllByRole('button')) {
      expect((button as HTMLButtonElement).disabled).toBe(true);
    }
  });

  it('el texto del modelo va como texto, nunca como HTML', async () => {
    await renderSuggestions((h) =>
      h.suggestions.set([{ kind: 'style_seo', reason: '<img src=x onerror=alert(1)>', before: 'Notas sueltas', after: '<b>Hola</b>' }]),
    );

    const style = item('style_seo');
    expect(style.querySelector('img')).toBeNull();
    expect(style.querySelector('b')).toBeNull();
    expect(style.textContent).toContain('<img src=x onerror=alert(1)>');
  });
});
