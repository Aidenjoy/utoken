import { Dialog } from '@base-ui/react/dialog'
import { ArrowRight, Download } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import type { ShowcaseWorkItem } from '../../plavo-site-data'
import { PlavoDialog } from './plavo-dialog'
import { WorkspaceLink } from './workspace-link'

/** 保留海报尺寸，接近可见区域时再设置图片地址，避免窄屏一次下载整组大图。 */
export function ShowcaseWork({ work }: { work: ShowcaseWorkItem }) {
  const { t } = useTranslation()
  const poster = useRef<HTMLImageElement>(null)
  const [nearby, setNearby] = useState(false)

  useEffect(() => {
    const image = poster.current
    if (!image || !('IntersectionObserver' in window)) {
      setNearby(true)
      return
    }
    const observer = new IntersectionObserver(
      ([entry]) => {
        if (!entry.isIntersecting) return
        setNearby(true)
        observer.disconnect()
      },
      { rootMargin: '240px 0px' }
    )
    observer.observe(image)
    return () => observer.disconnect()
  }, [])

  return (
    <PlavoDialog
      title={work.title}
      trigger={
        <button
          type='button'
          className='group relative aspect-video w-full overflow-hidden rounded-2xl border border-white/[0.08] bg-[#101218] text-left transition hover:border-white/25'
        >
          <img
            ref={poster}
            src={nearby ? work.coverImage : undefined}
            alt=''
            loading='lazy'
            decoding='async'
            className='h-full w-full object-cover transition-transform duration-500 motion-safe:group-hover:scale-105'
          />
          <span className='absolute inset-0 bg-linear-to-t from-black/95 via-black/20 to-transparent' />
          <span className='absolute top-2.5 right-2.5 rounded-md bg-black/75 px-2 py-1 text-xs font-medium text-white'>
            {t('View production workflow')}
          </span>
          <span className='absolute inset-x-0 bottom-0 flex items-end justify-between gap-2 p-4 text-white'>
            <span className='min-w-0'>
              <span className='text-xs text-zinc-200'>
                {work.categoryLabel}
              </span>
              <span className='mt-0.5 block truncate text-sm font-bold'>
                {work.title}
              </span>
            </span>
            <ArrowRight className='size-4 shrink-0' aria-hidden />
          </span>
        </button>
      }
    >
      <p className='mt-3 text-sm text-zinc-300'>{work.workflowSummary}</p>
      <ol className='mt-4 flex flex-wrap gap-2'>
        {work.nodes.map((step) => (
          <li
            key={step}
            className='rounded-lg border border-white/10 bg-[#151821] px-2.5 py-1 text-xs text-zinc-200'
          >
            {step}
          </li>
        ))}
      </ol>
      <div className='mt-6 flex flex-col-reverse gap-3 border-t border-white/[0.08] pt-4 sm:flex-row sm:flex-wrap sm:justify-end'>
        <Dialog.Close
          nativeButton={false}
          render={<a href='/#download' />}
          className='plavo-btn plavo-btn--glass plavo-btn--sm'
        >
          <Download className='size-3.5' />
          {t('Download desktop app')}
        </Dialog.Close>
        <WorkspaceLink
          showcase={work.id}
          className='plavo-btn plavo-btn--primary plavo-btn--sm'
        />
      </div>
    </PlavoDialog>
  )
}
