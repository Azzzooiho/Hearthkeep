// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { publicJoinQuery } from '../api/people'
import { AuthLayout } from '../components/AuthLayout'
import { JoinGuides } from '../components/JoinGuides'
import { JoinPack } from '../components/JoinPack'
import { Alert, Spinner } from '../components/ui'
import { taglineOf, useAccent } from '../look/look'
import { Banner, ServerIcon } from '../look/Pictures'
import { t } from '../lib/i18n'

/** What friends see when they open a server's link. No account needed. */
export function JoinPage() {
  const { token } = useParams({ from: '/join/$token' })
  const page = useQuery(publicJoinQuery(token))
  const accent = useAccent(page.data?.look)
  if (page.isPending) {
    return (
      <AuthLayout title={t('join:howToJoin2')}>
        <Spinner label={t('join:openingThePage')} />
      </AuthLayout>
    )
  }
  if (page.error) {
    return (
      <AuthLayout title={t('join:howToJoin2')}>
        <Alert tone="critical">{page.error.message}</Alert>
      </AuthLayout>
    )
  }
  const { name, game, look, guides, modpack, available } = page.data
  const base = `/api/v1/join/${encodeURIComponent(token)}`
  return (
    <AuthLayout
      title={t('join:join', { name })}
      subtitle={
        <>
          <span className="block text-fg">{taglineOf(look)}</span>
          {game}
        </>
      }
      style={accent}
      banner={<Banner look={look} base={base} className="h-28" />}
      icon={<ServerIcon look={look} base={base} className="size-14 rounded-2xl" />}
    >
      {modpack && (
        <div className="mb-6">
          <JoinPack pack={modpack} file={`${base}/modpack`} />
        </div>
      )}
      {available && guides?.length ? (
        <JoinGuides guides={guides} />
      ) : (
        <Alert tone="warning">{t('join:theAddressOfThisServer')}</Alert>
      )}
    </AuthLayout>
  )
}
