// sw.js - the chat page's service worker (W60-S01): keeps the page's own
// files for a start without the network, as Slack's does, and answers
// /from-the-worker itself, which the page asks to see that it is in charge.
const KEPT = ['/', '/report.js', '/chat.js', '/manifest.json'];
self.addEventListener('install', (e) => {
  e.waitUntil(caches.open('chat').then((c) => c.addAll(KEPT)).then(() => self.skipWaiting()));
});
self.addEventListener('activate', (e) => e.waitUntil(self.clients.claim()));
self.addEventListener('fetch', (e) => {
  const path = new URL(e.request.url).pathname;
  if (path === '/from-the-worker') e.respondWith(new Response('the worker'));
  else if (KEPT.includes(path)) e.respondWith(fetch(e.request).catch(() => caches.match(path)));
});
