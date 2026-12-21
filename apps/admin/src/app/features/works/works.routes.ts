import { Routes } from '@angular/router';

import { unsavedWorkChangesGuard } from './unsaved-changes.guard';

/** Trabajos del portafolio (ADR-041, punto 9), en su propio chunk. */
export const WORKS_ROUTES: Routes = [
  {
    path: '',
    title: 'Trabajos · Admin',
    loadComponent: () => import('./works-list.page').then((m) => m.WorksListPage),
  },
  {
    // `/works/new` y `/works/:id` comparten ruta, como en posts.
    path: ':id',
    title: 'Editor de trabajos · Admin',
    canDeactivate: [unsavedWorkChangesGuard],
    loadComponent: () => import('./work-editor.page').then((m) => m.WorkEditorPage),
  },
];
