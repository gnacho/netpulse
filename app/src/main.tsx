// Cuando el service worker instala una versión nueva y toma el control,
// recargamos la pestaña UNA vez: sin esto, tras cada despliegue el usuario
// quedaba en la app vieja hasta hacer dos recargas manuales.
let swReloaded = false
if ('serviceWorker' in navigator) {
  navigator.serviceWorker.addEventListener('controllerchange', () => {
    if (swReloaded) return
    swReloaded = true
    window.location.reload()
  })
}
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router'
import './index.css'
import './i18n'
import { applyBootPreferences } from './lib/theme-boot'
import { captureShareFromURL, hasShare, installShareFetch, prepareShareLink } from './lib/share'
import { bootPrivacy } from './lib/privacy'
import App from './App.tsx'

// Enlace compartido (issue #2266): guarda el token de la URL y centraliza el
// header Bearer antes del primer fetch de la app (AuthGate/DataProvider).
captureShareFromURL()
installShareFetch()

// Preferencias (tema/acento/densidad/reduce-motion) antes del primer paint.
applyBootPreferences()
// #2372: modo privacidad guardado por navegador (difumina datos en la UI).
bootPrivacy()

// #2266: un enlace de un solo uso se canjea ANTES del primer fetch de la app
// (AuthGate pide /api/auth/me) para no gastarlo en esa peticion; la sesion
// canjeada sustituye al token en sessionStorage.
function renderApp() {
  createRoot(document.getElementById('root')!).render(
    <BrowserRouter>
      <App />
    </BrowserRouter>,
  )
}
if (hasShare()) {
  void prepareShareLink().finally(renderApp)
} else {
  renderApp()
}
