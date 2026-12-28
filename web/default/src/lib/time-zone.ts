import i18n from 'i18next'

import { toIntlLocale } from '@/i18n/languages'

// 仅翻译时区的展示名称。跨夏令时的活动使用通用名称，提交和日期计算仍用原时区。
export function timeZoneLabel(zone: string): string {
  if (!zone) return ''
  // 部分浏览器会将 Urumqi 等城市直接拼进中文时区名，旧配置还可能使用 IANA 别名。
  switch (zone) {
    case 'PRC':
    case 'Asia/Shanghai':
    case 'Asia/Harbin':
    case 'Asia/Chongqing':
    case 'Asia/Chungking':
      return i18n.t('Beijing time')
    case 'Asia/Urumqi':
    case 'Asia/Kashgar':
      return i18n.t('Xinjiang time')
    case 'Asia/Hong_Kong':
    case 'Hongkong':
      return i18n.t('Hong Kong time')
    case 'Asia/Macau':
    case 'Asia/Macao':
      return i18n.t('Macao time')
    case 'Asia/Taipei':
    case 'ROC':
      return i18n.t('Taipei time')
    case 'UTC':
      return 'UTC'
  }
  try {
    const formatter = new Intl.DateTimeFormat(toIntlLocale(i18n.language), {
      timeZone: zone,
      timeZoneName: 'longGeneric',
    })
    return (
      formatter.formatToParts().find((p) => p.type === 'timeZoneName')?.value ??
      zone
    )
  } catch {
    // 浏览器时区库可能落后于服务端，保留原配置以便运营人员核对。
    return zone
  }
}
