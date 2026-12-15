import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

export function Pager({
  index,
  total,
  go,
}: {
  index: number
  total: number
  go: (value: number) => void
}) {
  const { t } = useTranslation()
  if (!index && total <= 20) return null
  return (
    <nav className='text-muted-foreground flex items-center justify-center gap-4 py-2 text-xs'>
      <Button variant='outline' disabled={!index} onClick={() => go(index - 1)}>
        {t('Previous page')}
      </Button>
      {index + 1} / {Math.ceil(total / 20)}
      <Button
        variant='outline'
        disabled={(index + 1) * 20 >= total}
        onClick={() => go(index + 1)}
      >
        {t('Next page')}
      </Button>
    </nav>
  )
}
