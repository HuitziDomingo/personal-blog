import { test as setup } from '@playwright/test';

import { login, run } from './support';

// Un solo login para los specs que solo necesitan un admin con sesión: guarda
// las cookies en el directorio temporal de la corrida (E2E_ADMIN_SESSION) y
// esos specs las cargan con test.use({ storageState: run.adminSession }). Los
// que prueban el login, el cierre de sesión o la contraseña inician la suya.
setup('sesión de admin compartida', async ({ page }) => {
  await login(page);
  await page.context().storageState({ path: run.adminSession });
});
