package ing.boykiss.aiusagewidgets.ui.dashboard

import ing.boykiss.aiusagewidgets.domain.*
import org.junit.Assert.*
import org.junit.Test

class UsageColumnsTest {
    private fun window(kind: UsageMetricKind, label: String = kind.name, used: Double? = 25.0) =
        UsageWindow(kind, label, used, used.remainingPercent(), null, null)

    @Test fun missingAndReorderedWindowsKeepTheirPositions() {
        val weekly = window(UsageMetricKind.LONG_WINDOW)
        val session = window(UsageMetricKind.SHORT_WINDOW)
        val columns = usageColumns(listOf(weekly, session))
        assertEquals(
            listOf(UsageMetricKind.SHORT_WINDOW, UsageMetricKind.LONG_WINDOW, UsageMetricKind.MONTHLY_WINDOW),
            columns.map { it.kind },
        )
        assertEquals(listOf(session), columns[0].windows)
        assertEquals(listOf(weekly), columns[1].windows)
        assertTrue(columns[2].windows.isEmpty())

        val monthly = window(UsageMetricKind.MONTHLY_WINDOW)
        val monthlyOnly = usageColumns(listOf(monthly))
        assertEquals(columns.map { it.kind }, monthlyOnly.map { it.kind })
        assertTrue(monthlyOnly[0].windows.isEmpty())
        assertTrue(monthlyOnly[1].windows.isEmpty())
        assertEquals(listOf(monthly), monthlyOnly[2].windows)
    }

    @Test fun multipleWindowsAndUnknownValuesArePreserved() {
        val sonnet = window(UsageMetricKind.LONG_WINDOW, "Sonnet", used = null)
        val opus = window(UsageMetricKind.LONG_WINDOW, "Opus", used = 100.0)
        val credits = window(UsageMetricKind.RESET_CREDITS)
        val columns = usageColumns(listOf(sonnet, credits, opus))
        assertEquals(listOf(sonnet, opus), columns[1].windows)
        assertNull(columns[1].windows[0].remainingPercent)
        assertEquals("Resets", columns.last().label)
        assertEquals(listOf(credits), columns.last().windows)
        assertEquals(3, columns.sumOf { it.windows.size })
    }
}
