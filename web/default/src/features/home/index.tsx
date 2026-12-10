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
import { DownloadPage } from './components/download/download-page'

/**
 * 友药柜画布官网。
 *
 * 纯静态下载页：所有安装包信息来自站点根目录的 /downloads.json，
 * 不请求任何后台接口，也不受后台「自定义首页内容」影响。
 */
export function Home() {
  return <DownloadPage />
}
