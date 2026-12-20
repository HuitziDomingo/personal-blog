/**
 * Forma de los datos que scripts/build-architecture.mjs genera desde
 * docs/architecture.architecture.json (BLOG-233). Las coordenadas son las del
 * JSON de archify: el SVG las usa tal cual en su viewBox.
 */
export type ComponentType = 'frontend' | 'backend' | 'database' | 'cloud' | 'security' | 'messagebus' | 'external';
export type ConnectionVariant = 'default' | 'emphasis' | 'dashed' | 'security';

export interface Box {
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
}

/** Una línea de texto del SVG y su línea base. */
export interface TextLine {
  readonly text: string;
  readonly y: number;
}

export interface ArchitectureComponent extends Box {
  readonly id: string;
  readonly type: ComponentType;
  readonly label: string;
  readonly sublabel: string;
  /** label y sublabel partidos para que quepan en la caja. */
  readonly labelLines: readonly TextLine[];
  readonly sublabelLines: readonly TextLine[];
}

/** Etiqueta de una flecha: su fondo y sus líneas, centradas en x + width / 2. */
export interface ConnectionLabel extends Box {
  readonly lines: readonly TextLine[];
}

export interface ArchitectureBoundary extends Box {
  readonly label: string;
  readonly wraps: readonly string[];
}

export interface ArchitectureConnection {
  readonly id: string;
  readonly from: string;
  readonly to: string;
  readonly fromLabel: string;
  readonly toLabel: string;
  readonly label: string;
  readonly variant: ConnectionVariant;
  /** Vértices del trazo ortogonal, del origen al destino. */
  readonly points: readonly (readonly [number, number])[];
  /** null si la conexión no tiene etiqueta. */
  readonly labelBox: ConnectionLabel | null;
}

export interface ArchitectureCard {
  readonly title: string;
  readonly items: readonly string[];
}

export interface ArchitectureDiagram {
  readonly title: string;
  readonly viewBox: Box;
  readonly components: readonly ArchitectureComponent[];
  readonly boundaries: readonly ArchitectureBoundary[];
  readonly connections: readonly ArchitectureConnection[];
  readonly cards: readonly ArchitectureCard[];
}
