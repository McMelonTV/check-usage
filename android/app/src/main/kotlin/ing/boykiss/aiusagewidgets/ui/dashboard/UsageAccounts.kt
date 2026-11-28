package ing.boykiss.aiusagewidgets.ui.dashboard

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import ing.boykiss.aiusagewidgets.R
import ing.boykiss.aiusagewidgets.domain.*
import kotlin.math.roundToInt

@Composable
internal fun UsageAccounts(state: DashboardState, now: Long, onEvent: (DashboardEvent) -> Unit) {
    val tiles = state.layout == DashboardLayout.TILES
    val fontScale = LocalDensity.current.fontScale.coerceAtLeast(1f)
    val groups = remember(state.snapshots) {
        state.snapshots.mapValues { (_, snapshot) -> groupedUsage(snapshot.providerId, snapshot.windows) }
    }
    Column(Modifier.fillMaxSize()) {
        Text(
            "Quota left · Time until reset",
            Modifier.padding(start = 16.dp, end = 16.dp, bottom = 8.dp),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        if (!tiles) QuotaHeadings(Modifier.padding(horizontal = 32.dp, vertical = 8.dp))
        LazyVerticalGrid(
            columns = if (tiles) GridCells.Adaptive(164.dp * fontScale) else GridCells.Fixed(1),
            modifier = Modifier.weight(1f),
            contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            items(
                items = state.accounts,
                key = { it.id.value },
                span = { account ->
                    val grouped = account.providerId.value in setOf("antigravity", "cursor")
                    GridItemSpan(if (tiles && grouped) minOf(2, maxLineSpan) else 1)
                },
            ) { account ->
                UsageAccount(
                    account = account,
                    providerName = state.providers.firstOrNull { it.id == account.providerId }?.displayName
                        ?: account.providerId.value,
                    snapshot = state.snapshots[account.id.value],
                    groups = groups[account.id.value].orEmpty(),
                    now = now,
                    tiles = tiles,
                    canManage = state.canManageAccounts,
                    onEvent = onEvent,
                )
            }
        }
    }
}

@Composable
private fun UsageAccount(
    account: ProviderAccount,
    providerName: String,
    snapshot: ProviderUsageSnapshot?,
    groups: List<UsageGroup>,
    now: Long,
    tiles: Boolean,
    canManage: Boolean,
    onEvent: (DashboardEvent) -> Unit,
) {
    val isBalance = account.providerId.value == "deepseek"
    val updateTime = snapshot?.fetchedAtEpochMillis?.takeIf { it > 0 }
    val updated = updateTime?.let { updatedLabel(it, now) }
    val saved = snapshot != null && (snapshot.freshness != DataFreshness.FRESH ||
        (updateTime != null && now - updateTime > 30 * 60_000L))
    var menu by remember { mutableStateOf(false) }
    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = MaterialTheme.shapes.large,
        color = MaterialTheme.colorScheme.surfaceContainer,
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            AccountIdentity(account, providerName, snapshot, isBalance, updated, canManage, tiles && groups.isEmpty(), menu, { menu = it }, onEvent)
            HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
            when {
                snapshot == null -> {
                    Text("Loading usage…", style = MaterialTheme.typography.bodyMedium)
                    LinearProgressIndicator(Modifier.fillMaxWidth())
                }
                groups.isNotEmpty() -> GroupedLimits(groups, now, tiles)
                else -> {
                    if (isBalance) {
                        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                            Text("Available balance", style = MaterialTheme.typography.bodyMedium)
                            Text(
                                snapshot.planLabel ?: account.planLabel ?: "—",
                                style = MaterialTheme.typography.titleMedium,
                                fontWeight = FontWeight.Bold,
                                color = MaterialTheme.colorScheme.primary,
                            )
                        }
                    }
                    if (snapshot.windows.isNotEmpty()) UsageLimits(snapshot.windows, null, now, tiles)
                    else if (!isBalance && snapshot.errorMessage == null) {
                        Text("No usage windows reported", style = MaterialTheme.typography.bodyMedium)
                    }
                }
            }
            if (account.authenticationState == AuthenticationState.SIGN_IN_REQUIRED) {
                TextButton(onClick = { onEvent(DashboardEvent.Reauthenticate(account)) }) {
                    Text("Sign in to update usage")
                }
            }
            if (snapshot?.errorMessage != null) {
                Surface(
                    onClick = { menu = true },
                    shape = MaterialTheme.shapes.small,
                    color = MaterialTheme.colorScheme.error.copy(alpha = 0.08f),
                    contentColor = MaterialTheme.colorScheme.error,
                ) {
                    Row(
                        Modifier.fillMaxWidth().padding(horizontal = 12.dp).heightIn(min = 48.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text("Usage unavailable", style = MaterialTheme.typography.bodyMedium)
                        Text("Details", style = MaterialTheme.typography.labelLarge)
                    }
                }
            }
            if (saved) {
                Text(
                    listOfNotNull("Saved usage", updated).joinToString(" · "),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}

@Composable
private fun GroupedLimits(groups: List<UsageGroup>, now: Long, tiles: Boolean) {
    if (tiles) QuotaHeadings()
    groups.forEachIndexed { index, group ->
        if (index > 0) HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(group.name, style = MaterialTheme.typography.titleSmall)
            UsageLimits(group.windows, group, now, tiles = false)
        }
    }
}

@Composable
private fun QuotaHeadings(modifier: Modifier = Modifier) {
    val fontScale = LocalDensity.current.fontScale.coerceAtLeast(1f)
    BoxWithConstraints(modifier.fillMaxWidth()) {
        if (maxWidth >= 252.dp * fontScale) {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                usageColumns(emptyList()).forEachIndexed { index, column ->
                    if (index > 0) Spacer(Modifier.width(1.dp))
                    Text(
                        column.label, Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        }
    }
}

@Composable
private fun AccountIdentity(
    account: ProviderAccount,
    providerName: String,
    snapshot: ProviderUsageSnapshot?,
    isBalance: Boolean,
    updated: String?,
    canManage: Boolean,
    tiles: Boolean,
    menu: Boolean,
    onMenuChange: (Boolean) -> Unit,
    onEvent: (DashboardEvent) -> Unit,
) {
    val hasCredits = account.providerId.hasResetCredits
    val credits = snapshot?.credits?.availableCount
    val creditLabel = when (credits) {
        null -> "Credits unknown"
        1 -> "1 credit"
        else -> "$credits credits"
    }
    val metadata = listOfNotNull(
        providerName.takeUnless { account.displayName.equals(it, ignoreCase = true) },
        (snapshot?.planLabel ?: account.planLabel).takeUnless { isBalance },
        creditLabel.takeIf { hasCredits },
    ).joinToString(" · ")
    Box(Modifier.fillMaxWidth()) {
        val fontScale = LocalDensity.current.fontScale.coerceAtLeast(1f)
        Column(
            Modifier.fillMaxWidth().heightIn(min = if (tiles) 72.dp * fontScale else 48.dp),
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Row(
                Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(4.dp),
                verticalAlignment = Alignment.Top,
            ) {
                Text(
                    account.displayName, Modifier.weight(1f),
                    style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold,
                )
                IconButton(onClick = { onMenuChange(true) }, modifier = Modifier.size(24.dp)) {
                    Icon(
                        painterResource(R.drawable.ic_more_vert),
                        contentDescription = "Manage ${account.displayName}",
                        modifier = Modifier.size(20.dp),
                    )
                }
            }
            if (metadata.isNotEmpty()) {
                Text(metadata, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            account.identityLabel?.let {
                Text(
                    it, style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1, overflow = TextOverflow.Ellipsis,
                )
            }
        }
        DropdownMenu(expanded = menu, onDismissRequest = { onMenuChange(false) }) {
            if (account.identityLabel != null || updated != null || snapshot?.errorMessage != null) {
                Column(Modifier.widthIn(max = 280.dp).padding(horizontal = 12.dp, vertical = 8.dp)) {
                    account.identityLabel?.let { Text(it, style = MaterialTheme.typography.bodySmall) }
                    updated?.let { Text(it, style = MaterialTheme.typography.bodySmall) }
                    snapshot?.errorMessage?.let {
                        Text(
                            it, Modifier.padding(top = 8.dp),
                            style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.error,
                        )
                    }
                }
                HorizontalDivider()
            }
            if (hasCredits) {
                DropdownMenuItem(text = { Text("Reset credits") }, onClick = {
                    onMenuChange(false)
                    onEvent(DashboardEvent.OpenResets(account))
                })
            }
            DropdownMenuItem(enabled = canManage, text = { Text("Rename shared account") }, onClick = {
                onMenuChange(false)
                onEvent(DashboardEvent.StartRenamingAccount(account))
            })
            DropdownMenuItem(text = { Text("Manage on server") }, onClick = {
                onMenuChange(false)
                onEvent(DashboardEvent.Reauthenticate(account))
            })
            DropdownMenuItem(enabled = canManage, text = { Text("Remove shared account") }, onClick = {
                onMenuChange(false)
                onEvent(DashboardEvent.StartRemovingAccount(account))
            })
        }
    }
}

@Composable
private fun UsageLimits(
    windows: List<UsageWindow>,
    group: UsageGroup?,
    now: Long,
    tiles: Boolean,
) {
    val columns = usageColumns(windows)
    val fontScale = LocalDensity.current.fontScale.coerceAtLeast(1f)
    BoxWithConstraints {
        val vertical = tiles || maxWidth < 84.dp * columns.size * fontScale
        if (vertical) {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                columns.forEachIndexed { index, column ->
                    if (index > 0) HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                    Column(Modifier.heightIn(min = 56.dp * fontScale)) {
                        LimitValues(column, group, now, tiles, label = column.label)
                    }
                }
            }
        } else {
            Row(
                Modifier.fillMaxWidth().height(IntrinsicSize.Min),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                columns.forEachIndexed { index, column ->
                    if (index > 0) VerticalDivider(Modifier.fillMaxHeight(), color = MaterialTheme.colorScheme.outlineVariant)
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        if (columns.size > 3) {
                            Text(column.label, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        LimitValues(column, group, now, tiles = false)
                    }
                }
            }
        }
    }
}

@Composable
private fun LimitValues(column: UsageColumn, group: UsageGroup?, now: Long, tiles: Boolean, label: String? = null) {
    if (column.windows.isEmpty()) {
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
            label?.let { Text(it, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant) }
            Text(
                "—",
                Modifier.clearAndSetSemantics { contentDescription = "${column.label} window not reported" },
                style = MaterialTheme.typography.titleMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    } else {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            column.windows.forEach { window ->
                if (column.windows.size > 1) Text(window.label, style = MaterialTheme.typography.bodySmall)
                UsageLimit(window, group, now, tiles, label)
            }
        }
    }
}

@Composable
private fun UsageLimit(
    window: UsageWindow,
    group: UsageGroup?,
    now: Long,
    tiles: Boolean,
    label: String? = null,
) {
    val remaining = window.remainingPercent
    val blocked = group?.isBlocked(window) == true
    val muted = MaterialTheme.colorScheme.onSurfaceVariant
    val color = when {
        remaining == null || blocked -> muted
        remaining <= 20 -> MaterialTheme.colorScheme.error
        else -> MaterialTheme.colorScheme.primary
    }
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
            label?.let { Text(it, Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium, color = muted) }
            Text(
                remaining?.roundToInt()?.let { "$it%" } ?: "—",
                Modifier.clearAndSetSemantics {
                    contentDescription = "${window.scope} ${window.label}, ${remaining?.roundToInt()?.let { "$it percent remaining" } ?: "not reported"}"
                },
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.Bold,
                color = color,
                textDecoration = if (blocked) TextDecoration.LineThrough else TextDecoration.None,
            )
        }
        if (tiles && remaining != null && !blocked) {
            LinearProgressIndicator(
                progress = { (remaining / 100).toFloat().coerceIn(0f, 1f) },
                modifier = Modifier.fillMaxWidth().height(3.dp),
                color = color,
            )
        }
        Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
            if (blocked) {
                Text(
                    "Blocked", Modifier.clearAndSetSemantics { contentDescription = "Blocked until weekly reset" },
                    style = MaterialTheme.typography.bodyMedium, color = muted,
                )
            }
            if (remaining == null) {
                Text("Not reported", style = MaterialTheme.typography.bodyMedium, color = muted)
            }
            window.resetsAtEpochSeconds?.let { epoch ->
                val reset = resetText(epoch, now)
                Text(
                    reset.removePrefix("Resets in "),
                    Modifier.clearAndSetSemantics { contentDescription = reset },
                    style = MaterialTheme.typography.bodyMedium,
                    color = muted,
                )
            }
        }
    }
}

private fun updatedLabel(fetchedAt: Long, now: Long): String {
    val minutes = ((now - fetchedAt) / 60_000L).coerceAtLeast(0)
    return if (minutes == 0L) "Updated just now" else "Updated ${minutes}m ago"
}
