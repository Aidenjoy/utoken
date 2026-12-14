# 友画官网长页面改造记录

- 分支：`yunb-creative-release`
- 设计参考：`youhua-longpage-assets/reference/longpage-design.png`（1024 × 1536）
- 范围：仅前端 `web/default`，未改动任何后端接口与创作业务代码
- 状态：已完成，等待评审后按流程合并（未提交、未推送、未部署）

## 一、素材接入

素材包按「独立图片 + 独立图标 + scoped 样式建议」使用，未将整张设计稿作为背景。

| 素材包路径 | 站点路径 | 用在哪 |
| --- | --- | --- |
| `hero/hero-canvas.webp` | `/youhua/hero/hero-canvas.webp` | 首屏右侧画布主视觉 |
| `sections/infinite-canvas.webp` | `/youhua/sections/infinite-canvas.webp` | 智能无限画布 |
| `sections/video-factory.webp` | `/youhua/sections/video-factory.webp` | AI 视频工厂 |
| `sections/model-try-on.webp` | `/youhua/sections/model-try-on.webp` | AI 模特穿搭 |
| `sections/product-hero.webp` | `/youhua/sections/product-hero.webp` | AI 爆款主图 |
| `sections/creative-design.webp` | `/youhua/sections/creative-design.webp` | AI 爆款设计 |
| `icons/*.svg` | 内联为 React 组件 `components/site/icons.tsx` | 功能图标、勾选、下载、箭头 |

品牌 Logo 按素材包 README 复用项目原有 `/icon.png`（友药柜 Cabinets），产品名统一为「友画」，未覆盖原 Logo 文件。
`reference/` 下的设计稿与预览索引仅作开发参考，未进入 `public`。

## 二、阶段记录

### 阶段一：骨架与样式系统

- 新增 `web/default/src/features/home/components/site/`：
  - `content.ts`：品牌、导航锚点、Hero 文案、五个功能区数据、下载区文案、安装提示、版权
  - `icons.tsx`：素材包图标内联为 React 组件（继承 `currentColor`）
  - `reveal.tsx`：`IntersectionObserver` 滚动入场容器，只触发一次，`prefers-reduced-motion` 下直接展示
  - `navigation.ts`：页内锚点滚动（平滑滚动 + `history.replaceState`）
  - `long-page.css`：全部样式限定在 `.yh-site` 作用域，独立暗色变量，不参与全局主题
- 样式要点：暗色底 `#0b0f20`、面板 `#141a2e`、橙色主色 `#ff7928 → #ef5a13`、紫色光效 `#a478ff`；渐变光斑、网格底纹、漂浮光晕、按钮扫光、卡片/截图悬浮位移。

### 阶段二：导航与主视觉

- `site-header.tsx`：吸顶毛玻璃导航、品牌标 + 竖线 + 「友画」、五个区块锚点、滚动高亮当前区块、滚动后加深背景、移动端折叠菜单；右侧保留工作台/登录入口（已登录 `/director`，未登录 `/login`）。
- `hero.tsx`：`AI 多模态创作平台` 徽标、「友画 / 让创意，自由生长」（渐变字）、副标题与介绍、主按钮「下载客户端」（有安装包直链时直接下载，否则滚动到下载区）、次按钮「进入工作台」、系统识别提示行、右侧画布截图。

### 阶段三：五个功能区

- `feature-list.tsx`：按设计稿顺序输出智能无限画布、AI 视频工厂、AI 模特穿搭、AI 爆款主图、AI 爆款设计；每区为「图标 + 标题 + 说明 + 四条要点」与独立配图；第 2、4 区使用浅色渐变带区分节奏；文字与配图左右分别入场。

### 阶段四：下载区与页脚

- `download-section.tsx`：标题两侧斜杠装饰、副标题、三平台卡片、安装提示（`#install-guide`）。
- `platform-card.tsx`：按设计稿改为暗色卡片（圆形平台图标、推荐徽章、版本信息、橙色下载按钮、底部彩色光带），**组件 props 与行为保持不变**。
- `site-footer.tsx`：Logo + 「友画 · AI 多模态创作画布」，下方为备案与版权信息（企业主体 / ICP 备案 / 公安备案 / 版权）。

### 阶段五：构建检查与复查

- `bun run typecheck`（tsgo）通过。
- `bun run build`（rsbuild）退出码 0，无报错。
- `oxlint`：新增目录无新增告警/错误（`features/home` 仅剩 2 处既有问题，位于未改动的 `use-detected-target.ts`、`use-download-config.ts`）。
- `copyright:check`：新增文件版权头齐备。
- 视觉复查：1440 / 1024 / 768 / 390 四档截图核对，修正了标题断行、按钮扫光溢出、推荐徽章被拉伸、平板下载卡列数、首屏垂直居中等 5 处问题。

### 阶段六：页脚备案信息调整

- 删除右下角「使用指南 / 用户协议 / 隐私政策」链接行（`FOOTER_LINKS`、页脚 `<nav>` 及对应 `yh-footer__links` 样式一并移除）。
- 新增页脚备案与版权信息块，数据集中在 `content.ts` 的 `LEGAL_NOTICE`：
  - 北京博研盛科科技有限公司 京ICP备20014826号-2
  - Copyright © 2023 北京博研盛科科技有限公司 版权所有
  - 京公网安备11010502054533
- 布局：备案与版权信息单层 flex 折行，桌面端一行、移动端三条纵向排列；`overflow-wrap: anywhere` 保证长备案号不横向溢出。
- 复查：1440 / 768 / 390 三档截图确认无溢出、无裁切；`typecheck`、`build`、`oxlint` 均通过。

### 阶段七：移除药品医疗器械备案行

- 按业务要求删除「药品医疗器械网络信息服务备案：(京)网药械信息备字（2023）第00228号」，`LEGAL_NOTICE` 由二维分组数组改为三条扁平数组（企业主体+ICP / 版权 / 公安备案）。
- `site-footer.tsx` 去掉 `.yh-footer__legal-row` 中间层，直接渲染 `<span>`；样式简化为单层 flex 折行。
- 复查：1440 单行、390 三行显示正常，无溢出；`typecheck`、`build`、`oxlint` 通过。

### 阶段八：页脚合并为单行

- 页脚由「品牌行 + 分隔线 + 备案行」两段式改为单行：品牌居左、备案与版权居右，`.yh-footer .yh-container` 使用 `flex` + `space-between` + `flex-wrap: wrap`（窄屏自然堆叠）。
- 品牌与备案之间的分隔线移到 `.yh-footer` 顶边，页脚内边距收敛为 20px。
- 复查：1440 一行显示（品牌 + 三条备案信息），1024 折为两行，768 / 390 纵向堆叠，均无溢出或裁切；`typecheck`、`build`、`oxlint` 通过。

## 三、保留的原有逻辑

| 能力 | 实现 |
| --- | --- |
| 下载配置 | 仍读取站点根 `/downloads.json`，`useDownloadConfig` 逻辑未改；缺失/异常时置灰「暂未发布」 |
| 系统识别 | `useDetectedTarget` 未改，Hero 提示与推荐卡片仍由识别结果驱动 |
| 登录态 | `useAuthStore` 判断：已登录 → `/director`，未登录 → `/login` |
| 下载直链 | 卡片按钮仍使用配置中的 `url`，`isUsableDownloadUrl` 校验未改 |
| 页面元信息 | 标题、描述、OG 信息随页面进入设置，离开时还原 |

未新增业务路由；导航链接只指向页面内锚点，页脚不再包含协议类链接，备案号以纯文本展示（如需跳转备案系统可后续改为外链）。

## 四、响应式断点

| 断点 | 行为 |
| --- | --- |
| ≥ 1080px | 双列功能区，导航完整展示 |
| ≤ 920px | 导航折叠为菜单，Hero 单列（文案在上，截图在下），功能区文字在上、配图在下 |
| ≤ 720px | 下载卡片单列 |
| ≤ 640px | 字号与间距收敛，页脚纵向排列 |
| `prefers-reduced-motion` | 关闭入场位移、漂浮与扫光动画 |

## 五、已知事项

- 构建命令退出码为 0 且输出资源清单，但当前沙箱环境不会把编译后的 `dist/static/**` 落到磁盘（`public` 拷贝与 `index.html` 正常写入）。因此视觉验证使用 `rsbuild dev` 完成；实际合并后请在 CI 或本地常规环境复核一次 `dist` 产物。
- 分区配图为设计稿的像素裁切（宽 577–607px），在高分屏上放大显示会略软；后续可用真实产品截图替换同名文件，无需改代码。
- 案例区中的播放按钮是静态图像的一部分，未做成可点击视频（素材包不含可播放视频）。
