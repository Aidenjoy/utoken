/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
/**
 * 官网内联图标，来自 youhua-longpage-assets/icons。
 *
 * 内联而非 <img>，以便继承 currentColor 与主题色。
 */
type IconProps = { className?: string }

/** 智能无限画布（节点与连线） */
export function CanvasIcon({ className }: IconProps) {
  return (
    <svg
      viewBox='0 0 24 24'
      fill='none'
      stroke='currentColor'
      strokeWidth='1.7'
      strokeLinecap='round'
      strokeLinejoin='round'
      aria-hidden='true'
      className={className}
    >
      <path d='M7 8.5 16.5 5M7 10l4.5 8M14 18l5-5M18 7l1 3' />
      <circle cx='5' cy='9' r='2.3' />
      <circle cx='18' cy='5' r='2.3' />
      <circle cx='20' cy='12' r='2.3' />
      <circle cx='12.5' cy='19' r='2.3' />
    </svg>
  )
}

/** AI 视频工厂（场记板） */
export function VideoFactoryIcon({ className }: IconProps) {
  return (
    <svg
      viewBox='0 0 24 24'
      fill='none'
      stroke='currentColor'
      strokeWidth='1.7'
      strokeLinecap='round'
      strokeLinejoin='round'
      aria-hidden='true'
      className={className}
    >
      <rect x='3' y='8' width='18' height='13' rx='2' />
      <path d='m3 8 1-4 16-2 1 4-18 2M7 3.7l3 3M13 3l3 3M10 12l5 3-5 3z' />
    </svg>
  )
}

/** AI 模特穿搭（服装） */
export function ModelTryOnIcon({ className }: IconProps) {
  return (
    <svg
      viewBox='0 0 24 24'
      fill='none'
      stroke='currentColor'
      strokeWidth='1.7'
      strokeLinecap='round'
      strokeLinejoin='round'
      aria-hidden='true'
      className={className}
    >
      <path d='m8 3-5 3-2 5 5 2v8h12v-8l5-2-2-5-5-3c0 4-8 4-8 0Z' />
    </svg>
  )
}

/** AI 爆款主图（图片框） */
export function ProductHeroIcon({ className }: IconProps) {
  return (
    <svg
      viewBox='0 0 24 24'
      fill='none'
      stroke='currentColor'
      strokeWidth='1.7'
      strokeLinecap='round'
      strokeLinejoin='round'
      aria-hidden='true'
      className={className}
    >
      <rect x='3' y='3' width='18' height='18' rx='2' />
      <circle cx='15.5' cy='8' r='1.7' />
      <path d='m3 17 5-6 4 4 3-3 6 6' />
    </svg>
  )
}

/** AI 爆款设计（图层） */
export function CreativeDesignIcon({ className }: IconProps) {
  return (
    <svg
      viewBox='0 0 24 24'
      fill='none'
      stroke='currentColor'
      strokeWidth='1.7'
      strokeLinecap='round'
      strokeLinejoin='round'
      aria-hidden='true'
      className={className}
    >
      <path d='m12 3 10 5-10 5L2 8l10-5ZM2 12l10 5 10-5M2 16l10 5 10-5' />
    </svg>
  )
}

/** 列表勾选标记 */
export function CheckIcon({ className }: IconProps) {
  return (
    <svg
      viewBox='0 0 24 24'
      fill='none'
      stroke='currentColor'
      strokeWidth='2'
      strokeLinecap='round'
      strokeLinejoin='round'
      aria-hidden='true'
      className={className}
    >
      <circle cx='12' cy='12' r='9' strokeOpacity='.55' />
      <path d='m8 12 3 3 6-7' />
    </svg>
  )
}

/** 下载箭头 */
export function DownloadIcon({ className }: IconProps) {
  return (
    <svg
      viewBox='0 0 24 24'
      fill='none'
      stroke='currentColor'
      strokeWidth='2'
      strokeLinecap='round'
      strokeLinejoin='round'
      aria-hidden='true'
      className={className}
    >
      <path d='M12 4v11m-5-5 5 5 5-5M5 19h14' />
    </svg>
  )
}

/** 箭头（指向工作台） */
export function ArrowRightIcon({ className }: IconProps) {
  return (
    <svg
      viewBox='0 0 24 24'
      fill='none'
      stroke='currentColor'
      strokeWidth='2'
      strokeLinecap='round'
      strokeLinejoin='round'
      aria-hidden='true'
      className={className}
    >
      <path d='M4 12h15M13 6l6 6-6 6' />
    </svg>
  )
}

/** 播放（进入工作台示意） */
export function PlayIcon({ className }: IconProps) {
  return (
    <svg
      viewBox='0 0 24 24'
      fill='none'
      stroke='currentColor'
      strokeWidth='2'
      strokeLinecap='round'
      strokeLinejoin='round'
      aria-hidden='true'
      className={className}
    >
      <circle cx='12' cy='12' r='9' />
      <path d='m10 8 6 4-6 4Z' fill='currentColor' stroke='none' />
    </svg>
  )
}

/** 平台标签上的四角星 */
export function SparkIcon({ className }: IconProps) {
  return (
    <svg
      viewBox='0 0 24 24'
      fill='currentColor'
      aria-hidden='true'
      className={className}
    >
      <path d='M12 2.6l1.6 5a4 4 0 0 0 2.8 2.8l5 1.6-5 1.6a4 4 0 0 0-2.8 2.8l-1.6 5-1.6-5a4 4 0 0 0-2.8-2.8l-5-1.6 5-1.6A4 4 0 0 0 10.4 7.6Z' />
    </svg>
  )
}
