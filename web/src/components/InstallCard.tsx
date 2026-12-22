// SPDX-License-Identifier: AGPL-3.0-or-later
import { Download } from 'lucide-react'
import { install, installWay, useInstallOffer, type InstallWay } from '../lib/install'
import { Button, Card, CardTitle } from './ui'
import { t } from '../lib/i18n'

const steps: Record<InstallWay, string> = {
  installed: t('install:youAreUsingTheApp'),
  ios: t('install:inSafariTapTheShare'),
  menu: t('install:openYourBrowsersMenuAnd'),
  insecure: t('install:yourBrowserOnlyInstallsApps'),
}

/** How to put the panel on this device's home screen. */
export function InstallCard() {
  const offer = useInstallOffer()
  return (
    <Card>
      <CardTitle>{t('install:useItLikeAnApp')}</CardTitle>
      <p className="text-sm">{t('install:putHearthkeepOnYourHome')}</p>
      {offer ? (
        <Button className="mt-3" icon={<Download className="size-4" />} onClick={() => void install(offer)}>
          {t('install:installTheApp')}
        </Button>
      ) : (
        <p className="mt-2 text-sm text-muted">{steps[installWay()]}</p>
      )}
    </Card>
  )
}
