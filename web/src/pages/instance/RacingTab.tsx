// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { Upload } from 'lucide-react'
import { useRef, useState } from 'react'
import { contentQuery, useInstallContent, useInstanceTemplate } from '../../api/games'
import { instanceQuery } from '../../api/instances'
import { Alert, Button, Card, CardTitle, Spinner } from '../../components/ui'
import { WeekendCard } from '../../components/WeekendCard'
import { formatBytes } from '../../lib/format'
import { can } from '../../lib/permissions'
import { t } from '../../lib/i18n'

/** The next race weekend, and the cars and tracks to choose from. */
export function RacingTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const template = useInstanceTemplate(inst)
  return (
    <div className="flex flex-col gap-4">
      {template?.features.racing && can(inst, 'racing') && <WeekendCard id={id} />}
      {template?.features.content && <ContentCard id={id} editable={can(inst, 'files.write')} />}
    </div>
  )
}

function ContentCard({ id, editable }: { id: string; editable: boolean }) {
  const content = useQuery(contentQuery(id))
  const install = useInstallContent(id)
  const fileRef = useRef<HTMLInputElement>(null)
  const [progress, setProgress] = useState<{
    sent: number
    total: number
  } | null>(null)
  const [added, setAdded] = useState<{
    cars: string[]
    tracks: string[]
  } | null>(null)
  const onFile = (file: File | undefined) => {
    if (!file) return
    setAdded(null)
    setProgress({ sent: 0, total: file.size })
    install.mutate(
      { file, onProgress: (sent) => setProgress({ sent, total: file.size }) },
      { onSuccess: (r) => setAdded(r), onSettled: () => setProgress(null) },
    )
  }
  return (
    <Card>
      <CardTitle
        action={
          editable && (
            <>
              <input
                ref={fileRef}
                type="file"
                accept=".zip,.tar,.tar.gz,.tgz"
                className="hidden"
                onChange={(e) => {
                  onFile(e.target.files?.[0])
                  e.target.value = ''
                }}
              />
              <Button
                icon={<Upload className="size-4" />}
                loading={install.isPending}
                onClick={() => fileRef.current?.click()}
              >
                {t('racing:addCarsOrTracks')}
              </Button>
            </>
          )
        }
      >
        {t('racing:carsAndTracks')}
      </CardTitle>
      <p className="mb-3 text-sm text-muted">{t('racing:uploadAZipWithCar')}</p>
      {progress && (
        <p className="mb-3 text-sm text-muted" role="status">
          {t('racing:uploadingOf', { sent: formatBytes(progress.sent), total: formatBytes(progress.total) })}
        </p>
      )}
      {install.error && (
        <div className="mb-3">
          <Alert tone="critical" title={t('racing:nothingWasAdded')}>
            {install.error.message}
          </Alert>
        </div>
      )}
      {added && (
        <div className="mb-3">
          <Alert tone="info" title={t('racing:added')}>
            {[
              ...added.cars.map((c) => t('racing:car', { c })),
              ...added.tracks.map((item) => t('racing:track', { t: item })),
            ].join(', ')}
            .
          </Alert>
        </div>
      )}
      {content.isPending ? (
        <Spinner label={t('racing:loadingCarsAndTracks')} />
      ) : content.error ? (
        <Alert tone="critical">{content.error.message}</Alert>
      ) : (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div>
            <h3 className="mb-2 text-sm font-semibold">{t('racing:cars', { number: content.data.cars.length })}</h3>
            {content.data.cars.length === 0 ? (
              <p className="text-sm text-muted">{t('racing:noneYet')}</p>
            ) : (
              <ul className="flex flex-col gap-1 text-sm">
                {content.data.cars.map((c) => (
                  <li key={c.id}>
                    <span className="font-medium">{c.name || c.id}</span>
                    <span className="text-muted">
                      {' '}
                      · {c.id} · {c.skins.length} {c.skins.length === 1 ? 'skin' : 'skins'}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </div>
          <div>
            <h3 className="mb-2 text-sm font-semibold">{t('racing:tracks', { number: content.data.tracks.length })}</h3>
            {content.data.tracks.length === 0 ? (
              <p className="text-sm text-muted">{t('racing:noneYet')}</p>
            ) : (
              <ul className="flex flex-col gap-1 text-sm">
                {content.data.tracks.map((item) => (
                  <li key={item.id}>
                    <span className="font-medium">{item.name || item.id}</span>
                    <span className="text-muted">
                      {' '}
                      · {item.id}
                      {item.layouts.some((l) => l) &&
                        ' ' + t('racing:layouts', { value: item.layouts.map((l) => l || '(main)').join(', ') })}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </div>
        </div>
      )}
    </Card>
  )
}
