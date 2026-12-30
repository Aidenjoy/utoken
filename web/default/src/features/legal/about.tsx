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
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

import { PublicLayout } from '@/components/layout'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { useSystemConfig } from '@/hooks/use-system-config'
import { useAuthStore } from '@/stores/auth-store'

import { ATTRIBUTION_NOTICE, ORIGINAL_PROJECT_URL } from './attribution'

const LICENSE_FILES = [
  {
    label: 'LICENSE（GNU AGPL v3.0 全文）',
    href: '/licenses/LICENSE',
  },
  {
    label: 'NOTICE（归属与附加条款）',
    href: '/licenses/NOTICE',
  },
  {
    label: 'THIRD-PARTY-LICENSES.md（第三方许可证清单）',
    href: '/licenses/THIRD-PARTY-LICENSES.md',
  },
]

/**
 * 关于与开源许可页面。
 *
 * 依据 NOTICE（AGPLv3 第 7 条附加条款）保留原项目归属与可见链接，
 * 并按第 7(c) 条标注本软件为修改版本。
 */
export function About() {
  const { t } = useTranslation()
  const { companyName, companyNameConfigured } = useSystemConfig()
  const signedIn = useAuthStore((s) => Boolean(s.auth.user))
  return (
    <PublicLayout>
      <div className='mx-auto max-w-3xl space-y-6 py-12'>
        <div className='space-y-2'>
          <h1 className='text-3xl font-semibold tracking-tight'>
            关于与开源许可
          </h1>
          <p className='text-muted-foreground text-sm'>
            About &amp; Open Source Licenses
          </p>
        </div>

        <section className='space-y-2 text-sm leading-relaxed'>
          <p>
            {t(
              'PLAVO brings storyboarding, character design and AI video generation into one workspace.'
            )}
          </p>
          {companyNameConfigured && companyName && (
            <p>{t('Operated by {{company}}', { company: companyName })}</p>
          )}
          <Link
            to='/rewards'
            search={{ tab: 'points', support: true }}
            preload={false}
            className='text-primary inline-block underline underline-offset-4'
          >
            {signedIn ? t('Contact support') : t('Sign in to contact support')}
          </Link>
        </section>

        <Card>
          <CardHeader>
            <CardTitle className='text-lg'>修改版本声明</CardTitle>
          </CardHeader>
          <CardContent className='space-y-3 text-sm leading-relaxed'>
            <p>
              本软件是<strong>经过修改的版本</strong>，基于开源项目 New API
              修改而来，当前形态为独立的纯 AI 创作业务平台。
              本修改版本与原项目维护者不存在隶属或背书关系。
            </p>
            <p>
              本软件依据 <strong>GNU Affero General Public License v3.0</strong>{' '}
              发布。修改版本不得歪曲本软件的来源（AGPLv3 第 7(c) 条）。
            </p>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className='text-lg'>原项目归属</CardTitle>
          </CardHeader>
          <CardContent className='space-y-3 text-sm leading-relaxed'>
            <p className='font-medium'>{ATTRIBUTION_NOTICE}</p>
            <p>
              原项目链接：
              <a
                href={ORIGINAL_PROJECT_URL}
                target='_blank'
                rel='noopener noreferrer'
                className='hover:text-primary underline underline-offset-4'
              >
                {ORIGINAL_PROJECT_URL}
              </a>
            </p>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className='text-lg'>许可证与源码获取</CardTitle>
          </CardHeader>
          <CardContent className='space-y-3 text-sm leading-relaxed'>
            <p>
              依据 AGPLv3 第 6 条，本软件的分发方须随软件提供或提供获取
              完整对应源码的途径。部署本修改版本的运营方应向其用户
              提供本修改版本的完整对应源码。
            </p>
            <ul className='list-disc space-y-1.5 pl-5'>
              {LICENSE_FILES.map((file) => (
                <li key={file.href}>
                  <a
                    href={file.href}
                    target='_blank'
                    rel='noopener noreferrer'
                    className='hover:text-primary underline underline-offset-4'
                  >
                    {file.label}
                  </a>
                </li>
              ))}
            </ul>
            <p className='text-muted-foreground text-xs'>
              上述许可证文件随本前端发布产物、容器镜像与独立二进制一同分发。
            </p>
          </CardContent>
        </Card>
      </div>
    </PublicLayout>
  )
}
