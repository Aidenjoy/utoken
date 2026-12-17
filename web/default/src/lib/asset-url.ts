/**
 * 仅展示时绕开旧站静态路由缓存的一周 404。素材原始值仍供模型引用，
 * 外部地址、已有签名和查询串保持不变。
 */
export function displayAssetUrl(url: string): string {
  return /^\/api\/local-file\/\d+_[0-9a-f-]{36}\.[a-z0-9]{2,5}$/.test(url)
    ? `${url}?v=2`
    : url
}
