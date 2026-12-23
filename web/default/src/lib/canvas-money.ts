// 渠道分、十进制元价和分数单价都只在展示时舍入一次，避免浮点误差与中间截断。
export function formatCanvasYuan(
  amount: string,
  divisor: number | string = 1,
  multiplier: string = '1'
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
  const numerator = BigInt(whole + fraction) * BigInt(multiplier) * 100n
  const cents = (numerator + parts / 2n) / parts
  return `¥${(cents / 100n).toLocaleString('en-US')}.${String(cents % 100n).padStart(2, '0')}`
}
