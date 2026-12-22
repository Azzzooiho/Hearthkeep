// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { publicJoinQuery } from '../api/people'
import { AuthLayout } from '../components/AuthLayout'
import { JoinGuides } from '../components/JoinGuides'
import { Alert, Spinner } from '../components/ui'

/** What friends see when they open a server's link. No account needed. */
export function JoinPage() {
  const { token } = useParams({ from: '/join/$token' })
  const page = useQuery(publicJoinQuery(token))
  if (page.isPending) {
    return (
      <AuthLayout title="How to join">
        <Spinner label="Opening the page" />
      </AuthLayout>
    )
  }
  if (page.error) {
    return (
      <AuthLayout title="How to join">
        <Alert tone="critical">{page.error.message}</Alert>
      </AuthLayout>
    )
  }
  const { name, game, guides, available } = page.data
  return (
    <AuthLayout title={`Join ${name}`} subtitle={game}>
      {available && guides?.length ? (
        <JoinGuides guides={guides} />
      ) : (
        <Alert tone="warning">
          The address of this server is not known right now. Ask the owner, or try again later.
        </Alert>
      )}
    </AuthLayout>
  )
}
