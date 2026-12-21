import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { Observable, of } from 'rxjs';

import { routes } from './app.routes';
import { PostPage } from './core/api/api-types';
import { PostListQuery, PostsApi } from './core/api/posts-api';
import { FakeMatchMedia, FakeStorage } from './core/browser/browser-fakes';
import { MATCH_MEDIA } from './core/browser/match-media';
import { FakeSession } from './core/session/session-fakes';
import { SessionService, SessionStatus } from './core/session/session.service';
import { THEME_STORAGE } from './core/theme/theme-storage';

/** Fake de PostsApi (ADR-015): una lista vacía. */
class EmptyPostsApi {
  list(query: PostListQuery): Observable<PostPage> {
    return of({ items: [], total: 0, limit: query.limit, offset: query.offset });
  }
}

async function setup(status: SessionStatus) {
  const session = Object.assign(new FakeSession(), { ensureLoaded: () => of(status) });
  if (status !== 'authenticated') {
    session.user.set(null);
  }
  TestBed.configureTestingModule({
    providers: [
      provideRouter(routes),
      { provide: SessionService, useValue: session },
      { provide: PostsApi, useClass: EmptyPostsApi },
      { provide: MATCH_MEDIA, useValue: new FakeMatchMedia().fn },
      { provide: THEME_STORAGE, useValue: new FakeStorage() },
    ],
  });

  const harness = await RouterTestingHarness.create();

  return { harness, router: TestBed.inject(Router) };
}

describe('rutas del admin', () => {
  it('con sesión, / lleva a /posts dentro del shell', async () => {
    const { harness, router } = await setup('authenticated');

    await harness.navigateByUrl('/');

    expect(router.url).toBe('/posts');
    expect(harness.routeNativeElement?.tagName).toBe('APP-ADMIN-SHELL');
    expect(harness.routeNativeElement?.querySelector('main app-posts-list-page')).toBeTruthy();
  });

  it('con sesión, /profile muestra el perfil dentro del shell (BLOG-163)', async () => {
    const { harness, router } = await setup('authenticated');

    await harness.navigateByUrl('/profile');

    expect(router.url).toBe('/profile');
    expect(harness.routeNativeElement?.querySelector('main app-profile-page')).toBeTruthy();
    expect(document.title).toBe('Perfil · Admin');
  });

  it('con sesión, /arquitectura muestra el diagrama dentro del shell (BLOG-233)', async () => {
    const { harness, router } = await setup('authenticated');

    await harness.navigateByUrl('/arquitectura');

    expect(router.url).toBe('/arquitectura');
    expect(harness.routeNativeElement?.querySelector('main app-architecture-page')).toBeTruthy();
    expect(document.title).toBe('Arquitectura · Admin');
  });

  it('sin sesión, /arquitectura lleva al login (BLOG-233)', async () => {
    const { harness, router } = await setup('anonymous');

    await harness.navigateByUrl('/arquitectura');

    expect(router.url).toBe('/login?returnUrl=%2Farquitectura');
    expect(document.querySelector('app-architecture-page')).toBeNull();
  });

  it('el login queda fuera del shell', async () => {
    const { harness, router } = await setup('anonymous');

    await harness.navigateByUrl('/login');

    expect(router.url).toBe('/login');
    expect(document.querySelector('app-admin-shell')).toBeNull();
    expect(document.querySelector('app-login-page')).toBeTruthy();
  });

  it('sin sesión, una ruta desconocida lleva al login con la URL de regreso', async () => {
    const { harness, router } = await setup('anonymous');

    await harness.navigateByUrl('/foo');

    expect(router.url).toBe('/login?returnUrl=%2Ffoo');
  });

  it('con sesión, una ruta desconocida lleva a /posts', async () => {
    const { harness, router } = await setup('authenticated');

    await harness.navigateByUrl('/foo');

    expect(router.url).toBe('/posts');
  });

  it('con sesión, /login lleva a /posts', async () => {
    const { harness, router } = await setup('authenticated');

    await harness.navigateByUrl('/login');

    expect(router.url).toBe('/posts');
  });

  it('sin sesión, /creditos se ve fuera del shell y vuelve al login (BLOG-130)', async () => {
    const { harness, router } = await setup('anonymous');

    await harness.navigateByUrl('/creditos');

    expect(router.url).toBe('/creditos');
    expect(document.querySelector('app-admin-shell')).toBeNull();
    expect(harness.routeNativeElement?.tagName).toBe('APP-CREDITS-PAGE');
    expect(harness.routeNativeElement?.querySelector('a[href="/login"]')?.textContent).toBe('Volver a iniciar sesión');
  });

  it('con sesión, /creditos también se ve y vuelve al admin', async () => {
    const { harness, router } = await setup('authenticated');

    await harness.navigateByUrl('/creditos');

    expect(router.url).toBe('/creditos');
    expect(harness.routeNativeElement?.querySelector('a[href="/posts"]')?.textContent).toBe('Volver al admin');
  });
});
