// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { backupDiskQuery, type BackupDisk } from '../api/backupDisk'
import { t } from '../lib/i18n'
import { Alert } from './ui'

const problems = {
  missing: [t('backupDisk:missingTitle'), t('backupDisk:missing')],
  broken: [t('backupDisk:brokenTitle'), t('backupDisk:broken')],
  full: [t('backupDisk:fullTitle'), t('backupDisk:full')],
  failed: [t('backupDisk:failedTitle'), t('backupDisk:failed')],
} as const

/** What is wrong with the backup disk, and what to do about it. */
export function BackupDiskProblem({ disk, link }: { disk: BackupDisk; link?: boolean }) {
  if (!disk.enabled || !disk.problem) return null
  const [title, text] = problems[disk.problem]
  return (
    <Alert tone="warning" title={title}>
      <p>{text}</p>
      {link && (
        <Link to="/backup-disk" className="inline-flex min-h-11 items-center font-medium text-accent">
          {t('backupDisk:openPage')}
        </Link>
      )}
      {!link && disk.detail && (
        <details>
          <summary className="cursor-pointer py-2">{t('backupDisk:details')}</summary>
          <p className="break-words">{disk.detail}</p>
        </details>
      )}
    </Alert>
  )
}

/** The same on the home screen, for administrators. */
export function BackupDiskWarning() {
  const { data } = useQuery(backupDiskQuery)
  return data ? <BackupDiskProblem disk={data} link /> : null
}
