// SPDX-License-Identifier: AGPL-3.0-or-later
import { Download, ExternalLink } from 'lucide-react'
import type { JoinPack as Pack } from '../api/people'
import { packSteps } from '../lib/join'
import { t } from '../lib/i18n'
import { Linked } from './JoinGuides'

const button =
  'inline-flex min-h-11 items-center gap-2 self-start rounded-lg bg-accent px-4 text-sm font-medium text-accent-fg'

/** The modpack players need, with a link to exactly that version. */
export function JoinPack({ pack, file }: { pack: Pack; file?: string }) {
  return (
    <section className="flex flex-col gap-3 rounded-xl border border-border bg-surface-2 p-4">
      <h3 className="font-semibold">{t('joinPack:youNeed', { name: pack.name, version: pack.version })}</h3>
      <p className="text-sm text-muted">{t('joinPack:why', { minecraft: pack.minecraft })}</p>
      {pack.url && (
        <a href={pack.url} target="_blank" rel="noreferrer noopener" className={button}>
          <ExternalLink className="size-4" aria-hidden /> {t('joinPack:openPage')}
        </a>
      )}
      {pack.download &&
        (file ? (
          <a href={file} download className={button}>
            <Download className="size-4" aria-hidden /> {t('joinPack:downloadPack')}
          </a>
        ) : (
          <p className="text-sm">{t('joinPack:ownerSends')}</p>
        ))}
      <ol className="flex list-decimal flex-col gap-1.5 pl-5 text-sm">
        {packSteps(pack).map((s) => (
          <li key={s}>
            <Linked text={s} />
          </li>
        ))}
      </ol>
    </section>
  )
}
