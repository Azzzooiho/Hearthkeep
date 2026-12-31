// SPDX-License-Identifier: AGPL-3.0-or-later
import type { NetworkView } from '../api/network'
import { CopyLine } from './CopyLine'
import { t } from '../lib/i18n'

const places: Record<NetworkView['addresses'][number]['place'], { label: string; hint: string }> = {
  home: { label: t('joinAddresses:atHome'), hint: t('joinAddresses:forPeopleOnTheSame') },
  internet: { label: t('joinAddresses:overTheInternet'), hint: t('joinAddresses:forEveryoneElseOnceThe') },
  tunnel: { label: t('joinAddresses:fromAnywhere'), hint: t('joinAddresses:throughPlayit') },
  tailscale: { label: t('joinAddresses:overTailscale'), hint: t('joinAddresses:forPeopleYouShareThis') },
}

/** The addresses to give to players, each with a copy button. */
export function JoinAddresses({ net }: { net: NetworkView }) {
  if (!net.addresses.length && !net.internetError)
    return <p className="text-sm text-muted">{t('joinAddresses:thereIsNoAddressFor')}</p>
  return (
    <ul className="flex flex-col gap-3 text-sm">
      {net.addresses.map((a) => (
        <li key={a.place} className="flex flex-col gap-1">
          <span className="font-medium">{places[a.place].label}</span>
          <CopyLine text={a.address} label={t('joinAddresses:copyTheAddress', { label: places[a.place].label })} />
          <span className="text-muted">{places[a.place].hint}</span>
        </li>
      ))}
      {net.internetError && (
        <li>
          <span className="font-medium">{t('joinAddresses:overTheInternet')}</span>
          <p className="text-muted">{net.internetError}</p>
        </li>
      )}
    </ul>
  )
}
