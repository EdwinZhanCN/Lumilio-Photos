import type { DefaultTheme } from 'vitepress'

/**
 * The manual's search, one index per language. VitePress builds it from the
 * shared themeConfig only: set in a locale's own config it is ignored.
 *
 * VitePress sends `tokenize` to the browser as source text, so it can use
 * nothing from outside its own body. Chinese has no spaces to split at, so a
 * run of characters becomes its overlapping pairs: 数据库 is 数据 and 据库. The
 * index and the query are cut alike, and the page that has most of a query's
 * pairs comes first.
 */
export const tokenize = (text: string) =>
    text
        .split(/[\n\r\p{Z}\p{P}]+/u)
        .flatMap((part) => part.match(/\p{Script=Han}+|\P{Script=Han}+/gu) ?? [])
        .flatMap((run) =>
            run.length > 2 && /^\p{Script=Han}/u.test(run)
                ? Array.from({ length: run.length - 1 }, (_, i) => run.slice(i, i + 2))
                : [run],
        )

export const search: DefaultTheme.Config['search'] = {
    provider: 'local',
    options: {
        miniSearch: { options: { tokenize } },
        locales: {
            'zh-cn': {
                translations: {
                    button: { buttonText: '搜索', buttonAriaLabel: '搜索' },
                    modal: {
                        displayDetails: '显示详细列表',
                        resetButtonTitle: '清空',
                        backButtonTitle: '关闭搜索',
                        noResultsText: '没有找到',
                        footer: {
                            selectText: '打开',
                            selectKeyAriaLabel: '回车键',
                            navigateText: '上下选择',
                            navigateUpKeyAriaLabel: '上方向键',
                            navigateDownKeyAriaLabel: '下方向键',
                            closeText: '关闭',
                            closeKeyAriaLabel: 'Esc 键',
                        },
                    },
                },
            },
        },
    },
}
