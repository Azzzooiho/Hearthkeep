// SPDX-License-Identifier: AGPL-3.0-or-later
import type { ReactElement } from 'react'
import { Trans as Base } from 'react-i18next'
import { tidy } from '../lib/i18n'

/** A sentence with links or bold parts in it: <1>…</1> in the text is components[1]. */
export function Trans(props: {
  i18nKey: string
  count?: number
  values?: Record<string, unknown>
  components: Record<number, ReactElement>
}) {
  return <Base {...props} values={tidy(props.values)} />
}
