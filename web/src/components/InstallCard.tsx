// SPDX-License-Identifier: AGPL-3.0-or-later
import { Download } from 'lucide-react'
import { install, installWay, useInstallOffer, type InstallWay } from '../lib/install'
import { Button, Card, CardTitle } from './ui'

const steps: Record<InstallWay, string> = {
  installed: 'You are using the app now.',
  ios: 'In Safari, tap the Share button, then "Add to Home Screen".',
  menu: 'Open your browser\'s menu and choose "Install app" or "Add to Home screen". If neither is there, this browser cannot install apps.',
  insecure:
    'Your browser only installs apps from addresses that start with https://, and this one does not. You can still add a shortcut: open the browser\'s menu and choose "Add to Home screen". It opens as a normal browser page.',
}

/** How to put the panel on this device's home screen. */
export function InstallCard() {
  const offer = useInstallOffer()
  return (
    <Card>
      <CardTitle>Use it like an app</CardTitle>
      <p className="text-sm">
        Put Hearthkeep on your home screen, and it opens full screen, without the browser around it.
      </p>
      {offer ? (
        <Button className="mt-3" icon={<Download className="size-4" />} onClick={() => void install(offer)}>
          Install the app
        </Button>
      ) : (
        <p className="mt-2 text-sm text-muted">{steps[installWay()]}</p>
      )}
    </Card>
  )
}
