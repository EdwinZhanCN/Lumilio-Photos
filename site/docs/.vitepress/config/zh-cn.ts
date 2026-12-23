import { zhcnNav } from '../navbar'
import { zhcnSidebar } from '../sidebar'
// @ts-ignore
import dayjs from 'dayjs'
import type { DefaultTheme, LocaleSpecificConfig } from 'vitepress'

export const zhcnConfig: LocaleSpecificConfig<DefaultTheme.Config> = {
    themeConfig: { // 主题设置
        returnToTopLabel: '返回顶部', // 更改手机端菜单文字显示
        nav: zhcnNav,
        sidebar: zhcnSidebar, // 侧边栏
        docFooter: { // 自定义上下页名
            prev: '上一篇', next: '下一篇'
        },
        darkModeSwitchLabel: '深浅模式', // 手机端深浅模式文字修改
        footer: { // 页脚
            copyright: `Copyright © ${dayjs().format("YYYY")} EdwinZhanCN`
        },
        outline: { // 大纲显示 1-6 级标题
            level: [1, 6],
            label: '目录'
        },
    }
}
