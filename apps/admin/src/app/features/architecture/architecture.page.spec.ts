import { render, screen, within } from '@testing-library/angular';

import { ARCHITECTURE } from './architecture.generated';
import { ArchitectureDiagram } from './architecture.model';
import { ARCHITECTURE_DIAGRAM, ArchitecturePage, COMPONENT_TYPE_LABELS, MIN_SCALE } from './architecture.page';

/** Diagrama chico escrito a mano (ADR-015): dos cajas en un límite y una fuera. */
const SMALL: ArchitectureDiagram = {
  title: 'Diagrama de prueba',
  viewBox: { x: 0, y: 0, width: 400, height: 200 },
  components: [
    { id: 'a', type: 'frontend', label: 'Web', sublabel: 'Next.js', x: 10, y: 10, width: 100, height: 50, labelLines: [{ text: 'Web', y: 30 }], sublabelLines: [{ text: 'Next.js', y: 45 }] },
    { id: 'b', type: 'backend', label: 'API', sublabel: '', x: 200, y: 10, width: 100, height: 50, labelLines: [{ text: 'API', y: 35 }], sublabelLines: [] },
    { id: 'c', type: 'database', label: 'Mongo', sublabel: 'posts', x: 200, y: 120, width: 100, height: 50, labelLines: [{ text: 'Mongo', y: 140 }], sublabelLines: [{ text: 'posts', y: 155 }] },
  ],
  boundaries: [{ label: 'Servidor', wraps: ['b', 'c'], x: 180, y: 0, width: 140, height: 190 }],
  connections: [
    {
      id: 'a-b',
      from: 'a',
      to: 'b',
      fromLabel: 'Web',
      toLabel: 'API',
      label: 'fetch',
      variant: 'emphasis',
      points: [[110, 35], [200, 35]],
      labelBox: { x: 140, y: 28, width: 30, height: 14, lines: [{ text: 'fetch', y: 38 }] },
    },
    { id: 'b-c', from: 'b', to: 'c', fromLabel: 'API', toLabel: 'Mongo', label: '', variant: 'dashed', points: [[250, 60], [250, 120]], labelBox: null },
  ],
  cards: [{ title: 'Nota', items: ['uno', 'dos'] }],
};

async function renderPage(diagram: ArchitectureDiagram = SMALL) {
  return render(ArchitecturePage, { providers: [{ provide: ARCHITECTURE_DIAGRAM, useValue: diagram }] });
}

describe('ArchitecturePage', () => {
  it('dibuja el SVG con nombre y viewBox', async () => {
    const { container } = await renderPage();

    const svg = screen.getByRole('img', { name: /Diagrama de prueba/ });
    expect(svg.getAttribute('viewBox')).toBe('0 0 400 200');
    expect(svg.querySelector('title')?.textContent).toBe('Diagrama de prueba');
    expect(container.querySelectorAll('svg.arq-svg polyline')).toHaveLength(2);
    expect(container.querySelector('svg.arq-svg polyline')?.getAttribute('points')).toBe('110,35 200,35');
    expect(container.querySelector('svg.arq-svg polyline')?.getAttribute('marker-end')).toBe('url(#arq-flecha-emphasis)');
    expect(container.querySelectorAll('.arq-node')).toHaveLength(3);
    expect(container.querySelectorAll('.arq-edge-label')).toHaveLength(1);
    expect(container.querySelector('.arq-boundary text')?.textContent).toBe('Servidor');
  });

  it('el diagrama se desplaza con el teclado y no se encoge de más', async () => {
    await renderPage();

    const region = screen.getByRole('region', { name: 'Diagrama, se desplaza en horizontal' });
    expect(region.getAttribute('tabindex')).toBe('0');
    expect((region.querySelector('svg') as SVGElement).style.minWidth).toBe(`${Math.round(400 * MIN_SCALE)}px`);
  });

  it('lista los componentes por límite, con sublabel y tipo', async () => {
    await renderPage();

    const section = screen.getByRole('region', { name: 'Componentes' });
    expect(within(section).getByRole('heading', { level: 3, name: 'Servidor' })).toBeTruthy();
    expect(within(section).getByRole('heading', { level: 3, name: 'Fuera de esos límites' })).toBeTruthy();
    const items = within(section).getAllByRole('listitem').map((li) => li.textContent?.replace(/\s+/g, ' ').trim());
    expect(items).toEqual(['API (Backend)', 'Mongo: posts (Base de datos)', 'Web: Next.js (Frontend)']);
  });

  it('lista las conexiones como «A → B: etiqueta»', async () => {
    await renderPage();

    const section = screen.getByRole('region', { name: 'Conexiones' });
    const items = within(section).getAllByRole('listitem').map((li) => li.textContent?.replace(/\s+/g, ' ').trim());
    expect(items).toEqual(['Web → hacia API: fetch (Flujo principal)', 'API → hacia Mongo (Secundaria)']);
  });

  it('muestra las notas', async () => {
    await renderPage();

    const section = screen.getByRole('region', { name: 'Notas' });
    expect(within(section).getByRole('heading', { level: 3, name: 'Nota' })).toBeTruthy();
    expect(within(section).getAllByRole('listitem').map((li) => li.textContent)).toEqual(['uno', 'dos']);
  });

  it('tiene un h1 y los h2 de cada sección', async () => {
    await renderPage();

    expect(screen.getByRole('heading', { level: 1, name: 'Arquitectura' })).toBeTruthy();
    expect(screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent)).toEqual([
      'Diagrama',
      'Componentes',
      'Conexiones',
      'Notas',
    ]);
  });

  it('con los datos generados del repo, dibuja y lista todos los componentes y conexiones', async () => {
    const { container } = await renderPage(ARCHITECTURE);

    expect(container.querySelectorAll('.arq-node')).toHaveLength(ARCHITECTURE.components.length);
    expect(container.querySelectorAll('svg.arq-svg polyline')).toHaveLength(ARCHITECTURE.connections.length);
    const components = within(screen.getByRole('region', { name: 'Componentes' })).getAllByRole('listitem');
    expect(components).toHaveLength(ARCHITECTURE.components.length);
    const connections = within(screen.getByRole('region', { name: 'Conexiones' })).getAllByRole('listitem');
    expect(connections).toHaveLength(ARCHITECTURE.connections.length);
    for (const component of ARCHITECTURE.components) {
      expect(
        components.some((li) => li.textContent?.includes(component.label) && li.textContent.includes(COMPONENT_TYPE_LABELS[component.type])),
        component.id,
      ).toBe(true);
    }
    for (const [i, connection] of ARCHITECTURE.connections.entries()) {
      expect(connections[i].textContent, connection.id).toContain(connection.label);
    }
    expect(screen.getByRole('img', { name: new RegExp(ARCHITECTURE.title) })).toBeTruthy();
  });

  it('el diagrama del repo tiene el límite de la API y sus notas', () => {
    expect(ARCHITECTURE.boundaries.length).toBeGreaterThan(0);
    expect(ARCHITECTURE.cards.length).toBeGreaterThan(0);
  });
});
