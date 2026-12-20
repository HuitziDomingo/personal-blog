import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { HlmToasterImports } from '@spartan-ng/helm/sonner';

import { ThemeService } from '../theme/theme.service';
import { TOAST_DURATION_MS } from './notifier';

/**
 * Donde aparecen los avisos de `Notifier` (BLOG-229): abajo a la derecha, con
 * el vidrio de las cards (`.admin-toast` en styles.css) y el tema del admin,
 * no el del sistema. Va en el shell: solo hay avisos con sesión.
 */
@Component({
  selector: 'app-toaster',
  imports: [HlmToasterImports],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hlm-toaster
      position="bottom-right"
      [theme]="theme.isDark() ? 'dark' : 'light'"
      [duration]="duration"
      [visibleToasts]="3"
      [toastOptions]="{ classes: { toast: 'admin-toast' } }"
    />
  `,
})
export class AppToaster {
  protected readonly theme = inject(ThemeService);
  protected readonly duration = TOAST_DURATION_MS;
}
