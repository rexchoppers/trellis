import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { Browser } from '@wailsio/runtime';
import { App } from './App';
import './index.css';

// A link followed in the webview would replace Trellis itself, so every web link goes to the browser.
// Capture phase, as table rows stop a link's click from bubbling.
const openInBrowser = (e: MouseEvent) => {
  const link = (e.target as Element).closest?.('a[href]') as HTMLAnchorElement | null;
  if (!link || !/^https?:$/.test(link.protocol) || link.origin === window.location.origin) return;
  e.preventDefault();
  void Browser.OpenURL(link.href);
};
document.addEventListener('click', openInBrowser, true);
document.addEventListener('auxclick', openInBrowser, true);

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
