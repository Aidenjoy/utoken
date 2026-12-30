// 渠道分、十进制元价和分数单价都只在展示时舍入一次，避免浮点误差与中间截断。
export function formatCanvasYuan(
  amount: string,
  divisor: number | string = 1,
  multiplier: string = '1',
  precision: 0 | 2 | 3 | 8 = 2
): string {
  if (
    !/^\d+(?:\.\d+|\/[1-9]\d*)?$/.test(amount) ||
    !/^[1-9]\d*$/.test(String(divisor)) ||
    !/^\d+$/.test(multiplier)
  ) {
    return '—'
  }

  const [value, denominator = '1'] = amount.split('/')
  const [whole, fraction = ''] = value.split('.')
  const parts =
    BigInt(denominator) * BigInt(divisor) * 10n ** BigInt(fraction.length)
  const scale = 10n ** BigInt(precision)
  const numerator = BigInt(whole + fraction) * BigInt(multiplier) * scale
  const cents = (numerator + parts / 2n) / parts
  const integer = (cents / scale).toLocaleString('en-US')
  const digits = String(cents % scale).padStart(precision, '0')
  return precision ? `¥${integer}.${digits}` : `¥${integer}`
}
