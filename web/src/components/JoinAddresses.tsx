// SPDX-License-Identifier: AGPL-3.0-or-later
import type { NetworkView } from '../api/network'
import { CopyLine } from './CopyLine'

const places: Record<NetworkView['addresses'][number]['place'], { label: string; hint: string }> = {
  home: { label: 'At home', hint: 'For people on the same network or Wi-Fi as this machine.' },
  internet: { label: 'Over the internet', hint: 'For everyone else, once the port is open on your router.' },
  tailscale: { label: 'Over Tailscale', hint: 'For people you share this machine with on Tailscale.' },
}

/** The addresses to give to players, each with a copy button. */
export function JoinAddresses({ net }: { net: NetworkView }) {
  if (!net.addresses.length && !net.internetError)
    return <p className="text-sm text-muted">There is no address for players to show.</p>
  return (
    <ul className="flex flex-col gap-3 text-sm">
      {net.addresses.map((a) => (
        <li key={a.place} className="flex flex-col gap-1">
          <span className="font-medium">{places[a.place].label}</span>
          <CopyLine text={a.address} label={`Copy the address: ${places[a.place].label}`} />
          <span className="text-muted">{places[a.place].hint}</span>
        </li>
      ))}
      {net.internetError && (
        <li>
          <span className="font-medium">Over the internet</span>
          <p className="text-muted">{net.internetError}</p>
        </li>
      )}
    </ul>
  )
}
