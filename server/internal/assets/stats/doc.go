// Package stats reads the library's photo statistics: focal lengths, camera
// and lens combinations, capture hours and months, daily activity, and the
// years with photos. [Reader] (built by [New]) covers the whole library, or
// one repository when a repository ID is valid; the statistics are not
// owner-scoped. It answers its own counts, never catalog rows.
package stats
