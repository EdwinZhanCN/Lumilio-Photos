/** The four layers of the "拆开看看" tile, top plate first. */
export const layers = [
  {
    name: 'Lumilio Agent',
    origin: '自己写',
    top: '#C08BFF',
    side: '#9A5FE6',
    text: '每次找到的照片先存成一个编号。并集、交集、相减都由程序来算，模型只负责想步骤。结果直接送到卡片上，不绕回模型。',
  },
  {
    name: 'Home Native',
    origin: '自己写',
    top: '#FFD84A',
    side: '#D9AC1C',
    text: '流明集和 Lumi 之间的约定。找节点、问它会什么、送图片、收结果，都走这一套。换一台机器出力，服务器不用改。',
  },
  {
    name: 'Native Shell',
    origin: '开源 nsh',
    top: '#FF8A5C',
    side: '#D9602F',
    text: '界面用 TSX 写，重活交给 Rust。现在跑在浏览器里，同一套代码的桌面版正在验证。',
  },
  {
    name: 'SQLite Vec1',
    origin: 'SQLite 官方扩展',
    top: '#5CC8FA',
    side: '#2A98CC',
    text: '语义向量和照片目录住在同一个 SQLite 文件里。5000 条以内逐条精确比，再多就训练近似索引。',
  },
] as const
