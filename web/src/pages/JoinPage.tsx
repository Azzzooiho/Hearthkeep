// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { publicJoinQuery } from '../api/people'
import { AuthLayout } from '../components/AuthLayout'
import { JoinGuides } from '../components/JoinGuides'
import { Alert, Spinner } from '../components/ui'
import { t } from '../lib/i18n'

/** What friends see when they open a server's link. No account needed. */
export function JoinPage() {
  const { token } = useParams({ from: '/join/$token' })
  const page = useQuery(publicJoinQuery(token))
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
  const { name, game, guides, available } = page.data
  return (
    <AuthLayout title={t('join:join', { name })} subtitle={game}>
      {available && guides?.length ? (
        <JoinGuides guides={guides} />
      ) : (
        <Alert tone="warning">{t('join:theAddressOfThisServer')}</Alert>
      )}
    </AuthLayout>
  )
}
