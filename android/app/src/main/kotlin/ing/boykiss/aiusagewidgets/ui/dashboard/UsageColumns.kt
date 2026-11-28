package ing.boykiss.aiusagewidgets.ui.dashboard

import ing.boykiss.aiusagewidgets.domain.UsageMetricKind
import ing.boykiss.aiusagewidgets.domain.UsageWindow

internal data class UsageColumn(val kind: UsageMetricKind, val label: String, val windows: List<UsageWindow>)

/** Reserve each window's position even when the server omits it or changes its ordering. */
internal fun usageColumns(windows: List<UsageWindow>): List<UsageColumn> {
    val columns = listOf(
        UsageColumn(UsageMetricKind.SHORT_WINDOW, "Session", windows.filter { it.kind == UsageMetricKind.SHORT_WINDOW }),
        UsageColumn(UsageMetricKind.LONG_WINDOW, "Weekly", windows.filter { it.kind == UsageMetricKind.LONG_WINDOW }),
        UsageColumn(UsageMetricKind.MONTHLY_WINDOW, "Monthly", windows.filter { it.kind == UsageMetricKind.MONTHLY_WINDOW }),
    )
    val credits = windows.filter { it.kind == UsageMetricKind.RESET_CREDITS }
    return if (credits.isEmpty()) columns else columns + UsageColumn(UsageMetricKind.RESET_CREDITS, "Credits", credits)
}
