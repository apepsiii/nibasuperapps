const CACHE = 'smk-niba-pwa-v3';
const STATIC_ASSETS = [
  '/manifest.json',
  '/favicon.ico',
  '/assets/pwa/favicon-16x16.png',
  '/assets/pwa/favicon-32x32.png',
  '/assets/pwa/icon-192.png',
  '/assets/pwa/icon-512.png',
  '/assets/pwa/icon-maskable-512.png',
  '/assets/pwa/apple-touch-icon.png'
];

const OFFLINE_HTML = `<!DOCTYPE html>
<html lang="id">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <meta name="theme-color" content="#F5F4F0">
  <title>Offline — SMK NIBA</title>
  <style>
    body { margin: 0; font-family: system-ui, -apple-system, sans-serif; background: #F5F4F0; color: #1C1917; min-height: 100vh; display: flex; align-items: center; justify-content: center; padding: 24px; }
    .card { max-width: 360px; width: 100%; background: #fff; border-radius: 28px; padding: 28px 24px; text-align: center; box-shadow: 0 18px 36px -14px rgba(28, 25, 23, 0.14); }
    .badge { width: 56px; height: 56px; border-radius: 18px; background: #FEF3C7; margin: 0 auto 14px; display: flex; align-items: center; justify-content: center; font-size: 26px; }
    h1 { font-size: 18px; margin: 0 0 8px; font-weight: 800; }
    p { font-size: 13px; line-height: 1.5; color: #78716C; margin: 0 0 20px; }
    button { background: #F9B932; color: #1C1917; border: none; border-radius: 9999px; padding: 12px 24px; font-size: 14px; font-weight: 700; cursor: pointer; }
  </style>
</head>
<body>
  <div class="card">
    <div class="badge">&#9728;&#65039;</div>
    <h1>Koneksi Terputus</h1>
    <p>Periksa koneksi internet Anda lalu muat ulang untuk melanjutkan akses Portal Siswa SMK NIBA.</p>
    <button type="button" onclick="location.reload()">Coba Muat Ulang</button>
  </div>
</body>
</html>`;

self.addEventListener('install', (event) => {
  event.waitUntil(
    caches.open(CACHE).then((cache) => cache.addAll(STATIC_ASSETS)).then(() => self.skipWaiting())
  );
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches.keys()
      .then((keys) => Promise.all(keys.filter((key) => key !== CACHE).map((key) => caches.delete(key))))
      .then(() => self.clients.claim())
  );
});

function isCacheablePublicAsset(pathname) {
  return pathname === '/manifest.json' ||
    pathname.startsWith('/assets/pwa/') ||
    pathname.startsWith('/assets/icons/') ||
    pathname.startsWith('/assets/banners/');
}

self.addEventListener('fetch', (event) => {
  if (event.request.method !== 'GET') return;
  const url = new URL(event.request.url);
  if (url.origin !== self.location.origin) return;

  if (url.pathname.startsWith('/api/') || url.pathname.startsWith('/assets/uploads/')) {
    return;
  }

  if (event.request.mode === 'navigate') {
    event.respondWith(
      fetch(event.request).catch(() => new Response(OFFLINE_HTML, {
        status: 503,
        headers: { 'Content-Type': 'text/html; charset=utf-8' }
      }))
    );
    return;
  }

  if (isCacheablePublicAsset(url.pathname)) {
    event.respondWith(
      caches.match(event.request).then((cached) => {
        const networkFetch = fetch(event.request).then((response) => {
          if (response && response.status === 200 && response.type === 'basic') {
            const copy = response.clone();
            caches.open(CACHE).then((cache) => cache.put(event.request, copy));
          }
          return response;
        });
        return cached || networkFetch;
      })
    );
  }
});
