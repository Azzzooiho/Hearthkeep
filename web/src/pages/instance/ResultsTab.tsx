// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate, useParams } from '@tanstack/react-router'
import { ChevronRight, Upload } from 'lucide-react'
import { useRef, useState } from 'react'
import { serverWords } from '../../api/client'
import { instanceQuery } from '../../api/instances'
import { racesQuery, recordsQuery, useUploadRace, type RaceKind, type RaceRecord } from '../../api/racing'
import { DriverName } from '../../components/DriverName'
import { SelectField } from '../../components/forms'
import { Alert, Button, Card, CardTitle, Spinner } from '../../components/ui'
import { t } from '../../lib/i18n'
import { can } from '../../lib/permissions'
import { lapTime, sessionName, trackLabel } from '../../lib/racing'

const when = (at: string) => new Date(at).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })

/** The sessions that were driven, and everyone's best laps. */
export function ResultsTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  return (
    <div className="flex flex-col gap-4">
      <ResultsCard id={id} />
      <RecordsCard id={id} />
    </div>
  )
}

function ResultsCard({ id }: { id: string }) {
  const { data: inst } = useQuery(instanceQuery(id))
  const [kind, setKind] = useState<RaceKind | ''>('')
  const [limit, setLimit] = useState(30)
  const q = useQuery(racesQuery(id, kind || undefined, limit))
  const upload = useUploadRace(id)
  const navigate = useNavigate()
  const file = useRef<HTMLInputElement>(null)
  const editable = can(inst, 'racing')
  const send = (f?: File) =>
    f &&
    upload.mutate(f, {
      onSuccess: (r) => void navigate({ to: '/instances/$id/results/$race', params: { id, race: String(r.id) } }),
    })
  return (
    <Card>
      <CardTitle
        action={
          editable && (
            <>
              <input
                ref={file}
                type="file"
                accept=".json"
                className="hidden"
                aria-label={t('races:addAResult')}
                onChange={(e) => {
                  send(e.target.files?.[0])
                  e.target.value = ''
                }}
              />
              <Button
                variant="secondary"
                icon={<Upload className="size-4" />}
                loading={upload.isPending}
                onClick={() => file.current?.click()}
              >
                {t('races:addAResult')}
              </Button>
            </>
          )
        }
      >
        {t('races:results')}
      </CardTitle>
      {q.isPending ? (
        <Spinner />
      ) : q.error ? (
        <Alert tone="critical">{q.error.message}</Alert>
      ) : (
        <div className="flex flex-col gap-4">
          <p className="text-sm text-muted">
            {q.data.automatic ? t('races:comeByThemselves') : t('races:mustBeUploaded')}
          </p>
          {upload.error && (
            <Alert tone="critical" title={t('races:notAdded')}>
              {upload.error.message}
            </Alert>
          )}
          {editable && q.data.problems.length > 0 && (
            <Alert tone="warning" title={t('races:couldNotRead', { count: q.data.problems.length })}>
              <p>{t('races:couldNotReadBody')}</p>
              <ul className="mt-1 list-inside list-disc">
                {q.data.problems.map((p) => (
                  <li key={p.file} className="break-words">
                    {t('races:problem', {
                      file: p.file,
                      why: serverWords(p) ?? p.text,
                    })}
                  </li>
                ))}
              </ul>
            </Alert>
          )}
          <div className="max-w-xs">
            <SelectField
              label={t('races:show')}
              value={kind}
              onChange={(e) => setKind(e.target.value as RaceKind | '')}
              options={[
                { value: '', label: t('races:everySession') },
                ...(['race', 'qualify', 'practice'] as const).map((k) => ({ value: k, label: sessionName(k) })),
              ]}
            />
          </div>
          {q.data.races.length === 0 ? (
            <div>
              <p className="font-medium">{t('races:nothingYet')}</p>
              <p className="text-sm text-muted">{t('races:driveSome')}</p>
            </div>
          ) : (
            <ul className="flex flex-col gap-2">
              {q.data.races.map((r) => (
                <li key={r.id}>
                  <Link
                    to="/instances/$id/results/$race"
                    params={{ id, race: String(r.id) }}
                    className="flex min-h-14 items-center gap-3 rounded-lg border border-border px-3 py-2 text-sm hover:border-accent"
                  >
                    <span className="min-w-0 grow">
                      <span className="block font-medium break-words">
                        {sessionName(r.kind)} · {trackLabel(r.track, r.layout)}
                      </span>
                      <span className="text-muted">
                        {[
                          when(r.at),
                          t('races:cars', { count: r.drivers }),
                          r.winner && t(r.kind === 'race' ? 'races:wonBy' : 'races:fastestWas', { name: r.winner }),
                          r.corrected && t('races:corrected'),
                        ]
                          .filter(Boolean)
                          .join(' · ')}
                      </span>
                    </span>
                    <ChevronRight className="size-4 shrink-0 text-muted" aria-hidden />
                  </Link>
                </li>
              ))}
            </ul>
          )}
          {q.data.more && limit < 200 && (
            <Button
              variant="secondary"
              loading={q.isPlaceholderData}
              onClick={() => setLimit(Math.min(200, limit + 50))}
            >
              {t('races:showMore')}
            </Button>
          )}
        </div>
      )}
    </Card>
  )
}

function RecordsCard({ id }: { id: string }) {
  const q = useQuery(recordsQuery(id))
  const [track, setTrack] = useState('')
  const [car, setCar] = useState('')
  const all = q.data ?? []
  if (!all.length) return null
  const tracks = [...new Map(all.map((r) => [r.track, trackLabel(r.trackName, r.layout)]))]
  const at = tracks.some(([k]) => k === track) ? track : tracks[0]![0]
  const here = all.filter((r) => r.track === at)
  const cars = [...new Map(here.map((r) => [r.model, r.car || r.model]))]
  const model = cars.some(([k]) => k === car) ? car : ''
  // Without a chosen car, everyone is there once, with their best.
  const seen = new Set<string>()
  const list = here.filter((r: RaceRecord) =>
    model ? r.model === model : !seen.has(r.driver.key) && !!seen.add(r.driver.key),
  )
  return (
    <Card>
      <CardTitle>{t('races:records')}</CardTitle>
      <div className="mb-4 grid grid-cols-1 gap-3 sm:grid-cols-2">
        <SelectField
          label={t('races:track')}
          value={at}
          onChange={(e) => setTrack(e.target.value)}
          options={tracks.map(([value, label]) => ({ value, label }))}
        />
        <SelectField
          label={t('races:car')}
          value={model}
          onChange={(e) => setCar(e.target.value)}
          options={[{ value: '', label: t('races:anyCar') }, ...cars.map(([value, label]) => ({ value, label }))]}
        />
      </div>
      <ol className="flex flex-col gap-1.5">
        {list.map((r, i) => (
          <li key={r.driver.key + r.model} className="flex items-baseline gap-3 text-sm">
            <span className="w-6 shrink-0 text-right text-muted tabular-nums">{i + 1}</span>
            <span className="min-w-0 grow">
              <DriverName person={r.driver} /> <span className="text-muted">{r.car || r.model}</span>
            </span>
            <Link
              to="/instances/$id/results/$race"
              params={{ id, race: String(r.race) }}
              className="shrink-0 font-medium tabular-nums underline decoration-border hover:decoration-accent"
            >
              {lapTime(r.time)}
            </Link>
          </li>
        ))}
      </ol>
      <p className="mt-3 text-sm text-muted">{t('races:recordsHint')}</p>
    </Card>
  )
}
