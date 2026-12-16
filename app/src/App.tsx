import { ShareUnitPage } from '@/components/ShareUnitPage'
import { ShareSitePage } from '@/components/ShareSitePage'
import { ShareDevicePage } from '@/components/ShareDevicePage'
import { isShareDevice, isShareSite, isShareUnit } from '@/lib/share'
import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { Route, Routes } from 'react-router'
import { Navigate } from 'react-router'
import { AuthGate } from '@/components/AuthGate'
import Layout from '@/components/Layout'
import { DataProvider } from '@/data/DataProvider'
import Home from '@/pages/Home'
import Login from '@/pages/Login'
import Routers from '@/pages/Routers'
import RouterDetail from '@/pages/RouterDetail'
import Devices from '@/pages/Devices'
import Topology from '@/pages/Topology'
import Alerts from '@/pages/Alerts'
import Roaming from '@/pages/Roaming'
import ChannelPlan from '@/pages/ChannelPlan'
import Reports from '@/pages/Reports'
import Rack from '@/pages/Rack'
import Orchestration from '@/pages/Orchestration'
import FirmwareUpgrades from '@/pages/FirmwareUpgrades'
import Settings from '@/pages/Settings'
import Help from '@/pages/Help'
import { WhatsNew } from '@/pages/WhatsNew'
import Placeholder from '@/pages/Placeholder'

/**
 * Jerarquía del frontend:
 *   ThemeProvider (inline en main.tsx) > AuthGate > DataProvider > Layout > Routes
 * La ruta `/login` queda FUERA del Layout y del gate.
 */
export default function App() {
  // El título del documento sigue el idioma (antes era ES fijo en
  // index.html, que no se traduce).
  const { t, i18n } = useTranslation()
  useEffect(() => {
    document.title = t('app.title')
  }, [t, i18n.language])

  return (
    <Routes>
      <Route path="/login" element={<Login />} />
      <Route
        element={
          <AuthGate>
            <DataProvider>
              <Layout />
            </DataProvider>
          </AuthGate>
        }
      >
        <Route
          index
          element={
            isShareUnit() ? (
              <ShareUnitPage />
            ) : isShareSite() ? (
              <ShareSitePage />
            ) : isShareDevice() ? (
              <ShareDevicePage />
            ) : (
              <Home />
            )
          }
        />
        <Route path="routers" element={<Routers />} />
        <Route path="routers/:id" element={<RouterDetail />} />
        {/* La vista de agentes vive ahora como sección de /routers (#284):
         * el route legacy redirige para no romper enlaces antiguos. */}
        <Route path="agents" element={<Navigate to="/routers" replace />} />
        <Route path="devices" element={<Devices />} />
        <Route path="topology" element={<Topology />} />
        <Route path="rack" element={<Rack />} />
        <Route path="alerts" element={<Alerts />} />
        <Route path="roaming" element={<Roaming />} />
        <Route path="wifi/channel-plan" element={<ChannelPlan />} />
        <Route path="firmware-upgrades" element={<FirmwareUpgrades />} />
        <Route path="integrations" element={<Navigate to="/settings" replace />} />
        <Route path="reports" element={<Reports />} />
        <Route path="orchestration" element={<Orchestration />} />
        <Route path="help" element={<Help />} />
        <Route path="whatsnew" element={<WhatsNew />} />
        <Route path="settings" element={<Settings />} />
        <Route path="*" element={<NotFound />} />
      </Route>
    </Routes>
  )
}

/** 404: its own component so the title goes through i18n like every other
 *  piece of text, instead of a hardcoded string in the route table. */
function NotFound() {
  const { t } = useTranslation()
  return <Placeholder title={t('common.notFound')} />
}
