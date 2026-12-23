// SPDX-License-Identifier: AGPL-3.0-or-later
import { useParams } from '@tanstack/react-router'
import { JoinPage } from './JoinPage'

/** The join page inside the panel. The public website has it without the panel. */
export function JoinRoute() {
  return <JoinPage token={useParams({ from: '/join/$token' }).token} />
}
