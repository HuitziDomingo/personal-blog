// Fake de WorksApi para los tests de las páginas (ADR-015). Solo lo importan
// los .spec.ts, así que no llega al bundle.
import { HttpErrorResponse } from '@angular/common/http';
import { Observable, of, throwError } from 'rxjs';

import { Work, WorkList, WorkWrite } from '../../core/api/api-types';
import { ApiError } from '../../core/http/api-error';

export const NOW = '2026-12-20T10:00:00.000Z';

export function storedWork(overrides: Partial<Work> = {}): Work {
  return {
    id: 'w1',
    slug: 'santo-sazon',
    client: '',
    role: '',
    stack: [],
    links: [],
    status: 'draft',
    order: 0,
    publishedAt: null,
    createdAt: NOW,
    updatedAt: NOW,
    es: { title: 'Santo Sazón', heading: '', summary: '', content: '' },
    en: { title: '', heading: '', summary: '', content: '' },
    ...overrides,
  };
}

/** Guarda los trabajos en memoria, imita las reglas del service y registra las llamadas. */
export class FakeWorksApi {
  works: Work[] = [];
  created: WorkWrite[] = [];
  updated: { id: string; body: WorkWrite }[] = [];
  reorders: string[][] = [];
  nextError: ApiError | null = null;

  list(): Observable<WorkList> {
    if (this.nextError) return this.fail();
    return of({ items: [...this.works] });
  }

  get(id: string): Observable<Work> {
    if (this.nextError) return this.fail();
    const work = this.works.find((item) => item.id === id);
    return work ? of(work) : throwError(() => ApiError.from(new HttpErrorResponse({ status: 404, error: { status: 404, title: 'Not Found' } }), 'work'));
  }

  create(body: WorkWrite): Observable<Work> {
    this.created.push(body);
    if (this.nextError) return this.fail();
    const work = this.toWork('w-new', body, null, this.works.length);
    this.works.push(work);
    return of(work);
  }

  update(id: string, body: WorkWrite): Observable<Work> {
    this.updated.push({ id, body });
    if (this.nextError) return this.fail();
    const index = this.works.findIndex((item) => item.id === id);
    const work = this.toWork(id, body, this.works[index] ?? null, index);
    this.works[index] = work;
    return of(work);
  }

  reorder(ids: readonly string[]): Observable<WorkList> {
    this.reorders.push([...ids]);
    if (this.nextError) return this.fail();
    this.works = ids.map((id, order) => ({ ...this.works.find((item) => item.id === id)!, order }));
    return of({ items: [...this.works] });
  }

  unpublish(): Observable<void> {
    return of(undefined);
  }

  private fail(): Observable<never> {
    const error = this.nextError!;
    this.nextError = null;
    return throwError(() => error);
  }

  private toWork(id: string, body: WorkWrite, previous: Work | null, order: number): Work {
    const locale = (value: WorkWrite['es'] | undefined) => ({
      title: value?.title ?? '',
      heading: value?.heading ?? '',
      summary: value?.summary ?? '',
      content: value?.content ?? '',
    });
    return {
      id,
      slug: body.slug,
      client: body.client ?? '',
      role: body.role ?? '',
      ...(body.startDate ? { startDate: body.startDate } : {}),
      ...(body.endDate ? { endDate: body.endDate } : {}),
      stack: [...new Set((body.stack ?? []).map((item) => item.toLowerCase()))],
      links: body.links ?? [],
      ...(body.cover ? { cover: body.cover } : {}),
      status: body.status,
      order,
      publishedAt: previous?.publishedAt ?? (body.status === 'published' ? NOW : null),
      createdAt: previous?.createdAt ?? NOW,
      updatedAt: NOW,
      es: locale(body.es),
      en: locale(body.en),
    };
  }
}
