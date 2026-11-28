package ing.boykiss.aiusagewidgets.ui.dashboard

import android.content.res.Configuration
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.tooling.preview.Preview
import ing.boykiss.aiusagewidgets.domain.*
import ing.boykiss.aiusagewidgets.ui.theme.UsageWidgetsTheme

@Preview(name = "Inline phone", widthDp = 412, heightDp = 915, uiMode = Configuration.UI_MODE_NIGHT_YES)
@Preview(name = "Inline small phone", widthDp = 320, heightDp = 720, uiMode = Configuration.UI_MODE_NIGHT_YES)
@Preview(name = "Inline large text", widthDp = 412, heightDp = 915, fontScale = 1.5f, uiMode = Configuration.UI_MODE_NIGHT_YES)
@Preview(name = "Inline light", widthDp = 412, heightDp = 915)
@Composable
private fun InlineUsagePreview() = UsagePreview(DashboardLayout.INLINE)

@Preview(name = "Tiles phone", widthDp = 412, heightDp = 915, uiMode = Configuration.UI_MODE_NIGHT_YES)
@Preview(name = "Tiles small phone", widthDp = 320, heightDp = 720, uiMode = Configuration.UI_MODE_NIGHT_YES)
@Preview(name = "Tiles large text", widthDp = 412, heightDp = 915, fontScale = 1.5f, uiMode = Configuration.UI_MODE_NIGHT_YES)
@Composable
private fun TilesUsagePreview() = UsagePreview(DashboardLayout.TILES)

@Preview(name = "Inline monthly and balance", widthDp = 412, heightDp = 915, uiMode = Configuration.UI_MODE_NIGHT_YES)
@Composable
private fun MonthlyInlinePreview() = UsagePreview(DashboardLayout.INLINE, startAt = 3)

@Preview(name = "Tiles monthly and balance", widthDp = 412, heightDp = 915, uiMode = Configuration.UI_MODE_NIGHT_YES)
@Composable
private fun MonthlyTilesPreview() = UsagePreview(DashboardLayout.TILES, startAt = 3)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun UsagePreview(layout: DashboardLayout, startAt: Int = 0) {
    UsageWidgetsTheme {
        Scaffold(topBar = { TopAppBar(title = { Text("Usage") }) }) { padding ->
            Surface(Modifier.padding(padding), color = MaterialTheme.colorScheme.background) {
                val state = previewState(layout)
                UsageAccounts(state.copy(accounts = state.accounts.drop(startAt)), PreviewNow, onEvent = {})
            }
        }
    }
}

private const val PreviewNow = 1_800_000_000_000L

private fun previewState(layout: DashboardLayout): DashboardState {
    fun window(kind: UsageMetricKind, used: Double?, hours: Int? = null, scope: String = "") = UsageWindow(
        kind, kind.name, used, used.remainingPercent(), hours?.let { PreviewNow / 1000 + it * 3600 }, null, scope,
    )
    fun account(id: String, provider: String, name: String, plan: String = "Pro", email: String? = null) =
        ProviderAccount(ProviderAccountId(id), ProviderId(provider), name, email, plan)
    val accounts = listOf(
        account("agy", "antigravity", "Antigravity"),
        account("claude", "claude", "Claude", email = "work@example.com"),
        account("codex", "codex", "Codex", "Team", email = "personal@example.com"),
        account("cursor", "cursor", "Cursor"),
        account("deepseek", "deepseek", "DeepSeek", "USD -0.16"),
        account("fireworks", "fireworks", "Fireworks Nexus"),
        account("nexus", "fireworks", "Nexus Work"),
    )
    val windows = listOf(
        // Deliberately reversed and incomplete to reproduce the reported layout.
        listOf(
            window(UsageMetricKind.LONG_WINDOW, 100.0, 111, "Gemini"),
            window(UsageMetricKind.SHORT_WINDOW, 0.0, 4, "Gemini"),
            window(UsageMetricKind.LONG_WINDOW, 100.0, 107, "Claude/GPT"),
        ),
        listOf(window(UsageMetricKind.SHORT_WINDOW, 0.0), window(UsageMetricKind.LONG_WINDOW, 100.0, 77)),
        listOf(window(UsageMetricKind.LONG_WINDOW, 25.0, 128), window(UsageMetricKind.SHORT_WINDOW, 35.0, 1)),
        listOf(
            window(UsageMetricKind.MONTHLY_WINDOW, 5.0, 294, "Cursor models"),
            window(UsageMetricKind.MONTHLY_WINDOW, 100.0, 294, "Other models"),
        ),
        emptyList(),
        listOf(window(UsageMetricKind.MONTHLY_WINDOW, 20.0, 176)),
        listOf(window(UsageMetricKind.MONTHLY_WINDOW, 13.0, 176), window(UsageMetricKind.SHORT_WINDOW, 63.0, 2)),
    )
    val snapshots = accounts.mapIndexed { index, account ->
        account.id.value to ProviderUsageSnapshot(
            providerId = account.providerId,
            accountId = account.id,
            windows = windows[index],
            credits = CreditMetric(0, 0, null).takeIf { account.providerId.hasResetCredits },
            fetchedAtEpochMillis = PreviewNow - 17 * 60_000,
            freshness = if (index == 0) DataFreshness.ERROR else DataFreshness.FRESH,
            errorMessage = "Provider usage unavailable. Check its login or adapter on the server.".takeIf { index == 0 },
            planLabel = account.planLabel,
        )
    }.toMap()
    val providers = listOf("Antigravity", "Claude", "Codex", "Cursor", "DeepSeek", "Fireworks Nexus").map { name ->
        ProviderDescriptor(ProviderId(name.substringBefore(' ').lowercase()), name, true, emptySet())
    }
    return DashboardState(accounts = accounts, snapshots = snapshots, providers = providers, layout = layout, loading = false)
}
