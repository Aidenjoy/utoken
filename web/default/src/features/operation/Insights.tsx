import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

import { selectClass } from './Editor'
import { useOperation } from './lib/api'

type Report = { Title: string; Columns: string[]; Rows: string[][] }
const ratios: Record<string, [string, string, string][]> = {
  'Next day retention': [
    ['New retention', 'Retained registrations', 'Previous registrations'],
  ],
  'Repeat logins': [['Active retention', 'Retained active', 'Previous active']],
  'Expiring memberships': [
    ['Renewal rate', 'Renewed periods', 'Expired periods'],
  ],
  'Registration funnel': [
    ['Creation rate', 'First creation', 'New users'],
    ['Payment rate', 'First payment', 'New users'],
  ],
  'Platform orders': [['Settlement rate', 'Settled calls', 'Calls']],
  'Participation funnel': [
    ['Completion rate', 'Completed users', 'Participants'],
    ['Reward rate', 'Rewarded users', 'Completed users'],
  ],
  'Membership sales': [['Renewal share', 'Renewals', 'Membership orders']],
}

function reportWithRates({ Title, Columns, Rows }: Report) {
  const rates = ratios[Title] ?? []
  return {
    Title,
    Columns: [...Columns, ...rates.map(([name]) => name)],
    Rows: Rows.map((row) => [
      ...row,
      ...rates.map(([, n, d]) => {
        const total = Number(row[Columns.indexOf(d)])
        return total > 0
          ? `${((100 * Number(row[Columns.indexOf(n)])) / total).toFixed(2)}%`
          : '—'
      }),
    ]),
  }
}

export function Insights({ uid, role }: { uid: number; role: number }) {
  const { t } = useTranslation()
  const [section, open] = useState('audience')
  const [filter, apply] = useState('')
  const report = useOperation<Report[]>(
    `insights?section=${section}&${filter}`,
    uid
  )
  const sections = ['audience', 'creation', 'activity', 'community']
  if (role >= 10) sections.push('sales', 'points', 'audit', 'costs', 'health')
  const orders = section === 'creation' || section === 'costs'
  const current = section === 'health' || section === 'audit'
  return (
    <section className='space-y-4'>
      <div className='flex flex-wrap gap-2'>
        {sections.map((key) => (
          <Button
            key={key}
            variant={key === section ? 'default' : 'outline'}
            onClick={() => {
              open(key)
              apply('')
            }}
          >
            {t(`Report ${key}`)}
          </Button>
        ))}
      </div>
      <p className='text-muted-foreground text-sm'>
        {t(`Report help ${section}`)}
      </p>
      <form
        key={section}
        className='flex flex-wrap items-end gap-2'
        onSubmit={(e) => {
          e.preventDefault()
          const params = new URLSearchParams()
          new FormData(e.currentTarget).forEach((v, k) => {
            if (v) params.set(k, String(v))
          })
          if (filter === params.toString()) void report.refetch()
          else apply(params.toString())
        }}
      >
        {!current &&
          ['from', 'to'].map((key) => (
            <label key={key}>
              {t(`Report ${key}`)}
              <Input name={key} type='date' />
            </label>
          ))}
        {role >= 10 &&
          (orders || section === 'points' || section === 'audit') && (
            <label>
              {t('User ID')}
              <Input name='user' inputMode='numeric' pattern='[0-9]+' />
            </label>
          )}
        {(section === 'activity' || section === 'points') && (
          <label>
            {t('Activity ID')}
            <Input name='activity' inputMode='numeric' pattern='[0-9]+' />
          </label>
        )}
        {orders && (
          <>
            <label>
              {t('Model')}
              <Input name='model' maxLength={128} />
            </label>
            <label>
              {t('Business')}
              <select name='business' className={selectClass}>
                <option value=''>{t('All')}</option>
                {['canvas', 'director', 'workbench'].map((k) => (
                  <option key={k}>{k}</option>
                ))}
              </select>
            </label>
          </>
        )}
        {section === 'audit' && (
          <label>
            {t('Page')}
            <Input
              type='number'
              name='page'
              min={1}
              max={1000000}
              defaultValue={1}
            />
          </label>
        )}
        <Button type='submit' disabled={report.isFetching}>
          {t('Refresh')}
        </Button>
      </form>
      {!current && (
        <p className='text-muted-foreground text-xs'>
          {t('Report date notice')}
        </p>
      )}
      {report.isFetching && <p role='status'>{t('Loading...')}</p>}
      {report.error && <p role='alert'>{report.error.message}</p>}
      <div className='grid gap-4 xl:grid-cols-2'>
        {report.data?.map(reportWithRates).map(({ Title, Columns, Rows }) => (
          <div
            className={`min-w-0 rounded-lg border p-4 ${Columns.length > 5 ? 'xl:col-span-2' : ''}`}
            key={Title}
          >
            <h3 className='mb-2 font-semibold'>{t(Title)}</h3>
            <div className='overflow-auto'>
              <table className='w-full text-sm whitespace-nowrap tabular-nums'>
                <thead>
                  <tr>
                    {Columns.map((c) => (
                      <th
                        scope='col'
                        className='text-muted-foreground p-2 text-start'
                        key={c}
                      >
                        {t(c)}
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {Rows.map((row) => (
                    <tr className='border-t' key={JSON.stringify(row)}>
                      {row.map((v, j) => (
                        <td className='p-2' key={Columns[j]}>
                          {Columns[j] === 'Reason' ? t(v) : v}
                        </td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            {!Rows.length && (
              <p className='text-muted-foreground p-2 text-sm'>
                {t('No data')}
              </p>
            )}
          </div>
        ))}
      </div>
    </section>
  )
}
