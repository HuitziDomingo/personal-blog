import { CanDeactivateFn } from '@angular/router';

import type { WorkEditorPage } from './work-editor.page';

/** Como el de posts: confirma en un diálogo del editor antes de salir con cambios sin guardar. */
export const unsavedWorkChangesGuard: CanDeactivateFn<WorkEditorPage> = (component) =>
  component.hasUnsavedChanges() ? component.confirmLeave() : true;
