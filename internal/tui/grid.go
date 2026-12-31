package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/McMelonTV/check-usage/internal/providers"
	"github.com/McMelonTV/check-usage/internal/storage"
	"github.com/McMelonTV/check-usage/internal/usage"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The grid layouts arrange accounts in two dimensions, grouped by provider.
// They are for reading at a glance: accounts are selected and managed in the
// list.
//
// Both keep color for "how much is left" and tell the time windows apart by
// shape: the 5-hour limit is the large, solid one and longer limits are thin.
//
//   - Tiles: the tile itself fills with the 5-hour limit, and each longer limit
//     is a line below it, cut into 7 days or 4 weeks.
//   - Cards: one box per provider with a row per account, holding a filled
//     block for the 5-hour limit and a line for the longer one.

const (
	tileMinWidth = 22
	tileHeight   = 3
	cardMinWidth = 48
	gridGap      = 2

	weekLabel  = "week"
	monthLabel = "month"
)

var (
	tileColor        = lipgloss.AdaptiveColor{Light: "#ECEFF3", Dark: "#1A1F28"}
	blockedTextColor = lipgloss.AdaptiveColor{Light: "#7A2323", Dark: "#A65A5A"}
	greenFill        = lipgloss.AdaptiveColor{Light: "#A8E0C2", Dark: "#1E5A42"}
	amberFill        = lipgloss.AdaptiveColor{Light: "#F5D49A", Dark: "#6A4A17"}
	redFill          = lipgloss.AdaptiveColor{Light: "#F4B7BE", Dark: "#702B37"}
	blueFill         = lipgloss.AdaptiveColor{Light: "#B5D8F5", Dark: "#1B4A73"}
	orangeFill       = lipgloss.AdaptiveColor{Light: "#FBD0AB", Dark: "#6B4418"}
	magentaFill      = lipgloss.AdaptiveColor{Light: "#F0C3E3", Dark: "#6E2F5B"}
	accentFill       = lipgloss.AdaptiveColor{Light: "#B2E0DA", Dark: "#1C534B"}

	// The second shades keep the blocks of neighboring card rows apart.
	greenFill2   = lipgloss.AdaptiveColor{Light: "#C3EAD4", Dark: "#184A37"}
	amberFill2   = lipgloss.AdaptiveColor{Light: "#F9E3BB", Dark: "#563D15"}
	redFill2     = lipgloss.AdaptiveColor{Light: "#F8CDD2", Dark: "#5B252F"}
	blueFill2    = lipgloss.AdaptiveColor{Light: "#CDE4F8", Dark: "#163D5F"}
	orangeFill2  = lipgloss.AdaptiveColor{Light: "#FCDEC5", Dark: "#573813"}
	magentaFill2 = lipgloss.AdaptiveColor{Light: "#F5D6EC", Dark: "#5A274B"}
	accentFill2  = lipgloss.AdaptiveColor{Light: "#CBEAE6", Dark: "#17443E"}
)

// semanticFillsFor are the muted counterparts of semanticPaletteFor, dark or
// light enough to carry text, in one of two shades.
func semanticFillsFor(theme string, second bool) semanticPalette {
	switch {
	case theme == "colorblind" && second:
		return semanticPalette{good: blueFill2, warning: orangeFill2, bad: magentaFill2}
	case theme == "colorblind":
		return semanticPalette{good: blueFill, warning: orangeFill, bad: magentaFill}
	case theme == "monochrome" && second:
		return semanticPalette{good: accentFill2, warning: accentFill2, bad: accentFill2}
	case theme == "monochrome":
		return semanticPalette{good: accentFill, warning: accentFill, bad: accentFill}
	case second:
		return semanticPalette{good: greenFill2, warning: amberFill2, bad: redFill2}
	default:
		return semanticPalette{good: greenFill, warning: amberFill, bad: redFill}
	}
}

// ---------------------------------------------------------------- canvas

type cellStyle struct {
	fg, bg lipgloss.TerminalColor
	bold   bool
}

type canvasCell struct {
	text  string // Empty for the second column of a wide character.
	style cellStyle
}

// canvas is a grid of terminal cells that later writes may overlap.
type canvas struct {
	width int
	rows  [][]canvasCell
}

// put writes text at x, y and clips it to the canvas. Without a background
// color, the cells keep the one they already had.
func (c *canvas) put(x, y int, text string, style cellStyle) {
	for len(c.rows) <= y {
		row := make([]canvasCell, c.width)
		for i := range row {
			row[i].text = " "
		}
		c.rows = append(c.rows, row)
	}
	state := -1
	for text != "" {
		var cluster string
		var width int
		cluster, text, width, state = ansi.FirstGraphemeCluster(text, state)
		if width == 0 {
			continue
		}
		if x < 0 || x+width > c.width {
			return
		}
		for i := range width {
			cell := canvasCell{style: style}
			if i == 0 {
				cell.text = cluster
			}
			if style.bg == nil {
				cell.style.bg = c.rows[y][x+i].style.bg
			}
			c.rows[y][x+i] = cell
		}
		x += width
	}
}

func (c *canvas) lines() []string {
	lines := make([]string, len(c.rows))
	for y, row := range c.rows {
		end := len(row)
		for end > 0 && row[end-1].text == " " && row[end-1].style.bg == nil {
			end--
		}
		var line strings.Builder
		for start := 0; start < end; {
			stop, run := start, ""
			for stop < end && row[stop].style == row[start].style {
				run += row[stop].text
				stop++
			}
			style := lipgloss.NewStyle().Bold(row[start].style.bold)
			if fg := row[start].style.fg; fg != nil {
				style = style.Foreground(fg)
			}
			if bg := row[start].style.bg; bg != nil {
				style = style.Background(bg)
			}
			line.WriteString(style.Render(run))
			start = stop
		}
		lines[y] = line.String()
	}
	return lines
}

// ---------------------------------------------------------------- data

// gridWindow is one limit of a lane.
type gridWindow struct {
	metric  providers.Metric
	label   string // "5h", "week", "month", or the scope of a model limit.
	parts   int    // How many days or weeks the window divides into.
	scoped  bool
	blocked bool
}

func (w gridWindow) known() bool { return w.metric.Used != nil }

func (w gridWindow) used() float64 {
	if w.metric.Used == nil {
		return 0
	}
	return usage.PercentValue(*w.metric.Used)
}

// gridLane is one independent allowance: an account, or one of its model pools.
type gridLane struct {
	row      int // Index in Model.rows; the pools of one account share it.
	name     string
	fullName string
	session  *gridWindow
	long     []gridWindow
	message  string // Shown instead of limits: loading, or what is wrong.
	balance  string // Text reported besides any limits, and what to call it.
	about    string
	alert    bool
	stale    bool
	resets   int
}

func (l gridLane) windows() []gridWindow {
	if l.session == nil {
		return l.long
	}
	return append([]gridWindow{*l.session}, l.long...)
}

// gridStatus says whether a lane can be used now and which reset matters: the
// one that brings it back when a limit is used up, or else the tightest one's.
type gridStatus struct {
	known, ready bool
	used         float64 // Of the tightest limit.
	resetAt      *int64
}

func (l gridLane) status() gridStatus {
	if l.alert {
		return gridStatus{known: true} // Unusable until someone signs in.
	}
	status := gridStatus{ready: true, used: -1}
	windows := slices.DeleteFunc(slices.Clone(l.windows()), func(w gridWindow) bool { return !w.known() })
	shared := slices.DeleteFunc(slices.Clone(windows), func(w gridWindow) bool { return w.scoped })
	if len(shared) == 0 && len(windows) > 0 {
		return poolStatus(windows)
	}
	// A used-up model limit leaves the rest of the account usable.
	for _, w := range shared {
		status.known = true
		used, resetAt := w.used(), w.metric.ResetAt
		switch {
		case used >= 100 && status.ready:
			status.ready, status.used, status.resetAt = false, used, resetAt
		case used >= 100:
			if resetAt != nil && (status.resetAt == nil || *resetAt > *status.resetAt) {
				status.resetAt = resetAt
			}
		case status.ready && used > status.used:
			status.used, status.resetAt = used, resetAt
		}
	}
	status.ready = status.ready && status.known
	return status
}

// poolStatus is the status of an account with nothing but model limits: it is
// usable while any of them is.
func poolStatus(pools []gridWindow) gridStatus {
	status := gridStatus{known: true, used: 100}
	for _, w := range pools {
		used, resetAt := w.used(), w.metric.ResetAt
		switch {
		case used < 100 && (!status.ready || used < status.used):
			status.ready, status.used, status.resetAt = true, used, resetAt
		case used >= 100 && !status.ready && resetAt != nil && (status.resetAt == nil || *resetAt < *status.resetAt):
			status.resetAt = resetAt
		}
	}
	return status
}

// gridGroup is a run of lanes under one heading.
type gridGroup struct {
	heading string
	short   string // Says enough by itself when the heading does not fit.
	lanes   []gridLane
}

func (g gridGroup) title(width int) string {
	if g.short != "" && lipgloss.Width(g.heading) > width && lipgloss.Width(g.short) <= width {
		return g.short
	}
	return ansi.Truncate(g.heading, max(0, width), "…")
}

func newGridWindow(row usage.Row, metric providers.Metric) gridWindow {
	w := gridWindow{metric: metric, scoped: metric.IsScoped(), blocked: usage.IsSlotBlockedByLongerWindow(row, metric.Slot)}
	switch {
	case w.scoped:
		// The slot is borrowed, so it says nothing about the window's length.
		w.label, w.parts = usage.ScopedMarker+" "+metric.Scope, 1
	case metric.Slot == providers.SessionSlot:
		w.label, w.parts = "5h", 5
	case metric.Slot == providers.WeeklySlot:
		w.label, w.parts = weekLabel, 7
	default:
		w.label, w.parts = monthLabel, 4
	}
	return w
}

func newGridLane(index int, row usage.Row, name, fullName string) gridLane {
	if strings.TrimSpace(name) == "" {
		name, fullName = "(unnamed)", "(unnamed)"
	}
	lane := gridLane{row: index, name: name, fullName: fullName, stale: row.Stale || row.ResetsStale}
	if row.AuthRequired {
		lane.message, lane.alert = usage.SlotText(row, providers.SessionSlot, time.Time{}), true
		return lane
	}
	if row.Loading {
		lane.message = "loading…"
		return lane
	}
	for _, metric := range row.Metrics {
		if metric.Kind == providers.Text {
			if lane.balance == "" {
				lane.about = strings.ToLower(usage.FirstNonEmpty(metric.Label, "balance"))
			} else {
				lane.balance += " · "
			}
			lane.balance += usage.MetricText(metric, time.Time{})
			continue
		}
		w := newGridWindow(row, metric)
		if metric.Slot == providers.SessionSlot && !w.scoped && lane.session == nil {
			lane.session = &w
		} else {
			lane.long = append(lane.long, w)
		}
	}
	if row.SupportsResetCredits {
		count, _, _ := strings.Cut(usage.ResetSlotText(row), ",")
		lane.resets, _ = strconv.Atoi(strings.TrimSpace(count))
	}
	if lane.balance == "" && len(lane.windows()) == 0 {
		lane.message = "unavailable"
	}
	return lane
}

// gridGroups splits the rows into headed groups. Accounts of one provider
// share a group; an account with several model pools forms its own.
func (m Model) gridGroups() []gridGroup {
	accounts := map[string]int{}
	for _, row := range m.rows {
		accounts[row.Provider]++
	}
	var groups []gridGroup
	joinable := false
	for index, row := range m.rows {
		brand, _, _ := strings.Cut(row.Provider, " ")
		short := row.Name
		if rest, ok := strings.CutPrefix(short, brand+" "); ok && strings.TrimSpace(rest) != "" {
			short = strings.TrimSpace(rest)
		}
		if usage.HasMetricGroups(row) {
			group := gridGroup{heading: row.Provider}
			if row.Name != row.Provider && strings.TrimSpace(short) != "" {
				group.heading += " · " + short
				if accounts[row.Provider] > 1 {
					// Another account has the same pools, so its name matters most.
					group.short = short
				}
			}
			for _, part := range usage.MetricRows(row) {
				pool := usage.MetricGroupName(part)
				full := pool
				if accounts[row.Provider] > 1 {
					full = row.Name + " " + pool
				}
				group.lanes = append(group.lanes, newGridLane(index, usage.MetricGroupValues(part), pool, full))
			}
			groups, joinable = append(groups, group), false
			continue
		}
		if !joinable || m.rows[index-1].Provider != row.Provider {
			groups = append(groups, gridGroup{heading: row.Provider})
			joinable = true
		}
		last := &groups[len(groups)-1]
		last.lanes = append(last.lanes, newGridLane(index, row, short, row.Name))
	}
	return groups
}

// ---------------------------------------------------------------- styling

func (m Model) displayValue(w gridWindow) float64 {
	if m.showRemaining() {
		return 100 - w.used()
	}
	return w.used()
}

func (m Model) windowColor(w gridWindow, stale bool, palette semanticPalette) lipgloss.TerminalColor {
	if w.blocked {
		return blockedColor
	}
	if stale {
		return palette.warning
	}
	return palette.forUsage(w.used())
}

// percentText is the window's percentage, or empty when percentages are off.
func (m Model) percentText(w gridWindow) string {
	if !m.settings.PercentVisible() {
		return ""
	}
	if !w.known() {
		return "-"
	}
	if used := w.used(); used >= 99.5 && used < 100 {
		// Nearly empty must not read as empty.
		if m.showRemaining() {
			return "<1%"
		}
		return ">99%"
	}
	return fmt.Sprintf("%.0f%%", m.displayValue(w))
}

// resetText is the window's countdown, or empty when countdowns are off.
func (m Model) resetText(resetAt *int64, used float64, now time.Time) string {
	if !m.settings.ResetVisible() || resetAt == nil {
		return ""
	}
	if used <= 0 && *resetAt <= now.Unix() {
		return "" // An untouched window has nothing to count down to.
	}
	text := usage.ResetCountdownText(resetAt, now)
	if days, _, ok := strings.Cut(text, "d"); ok && len(days) > 2 {
		return days + "d" // Hours do not matter months ahead.
	}
	return text
}

func (m Model) percentStyle(w gridWindow, stale bool) cellStyle {
	switch {
	case w.blocked:
		return cellStyle{fg: blockedTextColor}
	case !w.known() || m.showRemaining() && w.used() >= 100:
		return cellStyle{fg: mutedColor}
	default:
		return cellStyle{fg: m.windowColor(w, stale, semanticPaletteFor(m.settings.ColorTheme)), bold: true}
	}
}

// laneNameStyle fades names of lanes that are waiting for a reset.
func laneNameStyle(lane gridLane) cellStyle {
	if status := lane.status(); status.known && !status.ready && !lane.alert {
		return cellStyle{fg: mutedColor}
	}
	return cellStyle{fg: textColor}
}

func (m Model) messageStyle(lane gridLane) cellStyle {
	switch {
	case lane.alert:
		return cellStyle{fg: redColor, bold: true}
	default:
		return cellStyle{fg: mutedColor}
	}
}

func (m Model) labelStyle(w gridWindow) cellStyle {
	if w.scoped && m.settings.ColorTheme != "monochrome" {
		return cellStyle{fg: scopedColor}
	}
	return cellStyle{fg: mutedColor}
}

// longResetStyle is louder once the limit is used up: when it comes back is
// then the news.
func longResetStyle(w gridWindow) cellStyle {
	if w.used() >= 100 {
		return cellStyle{fg: textColor}
	}
	return cellStyle{fg: mutedColor}
}

// blockFill is how many cells of a 5-hour block are filled, and with what.
// Unknown and blocked limits stay unfilled.
func (m Model) blockFill(w gridWindow, width int, second, stale bool) (int, lipgloss.TerminalColor) {
	if w.blocked || !w.known() {
		return 0, nil
	}
	return filledCells(m.displayValue(w), width), m.windowColor(w, stale, semanticFillsFor(m.settings.ColorTheme, second))
}

// fills reports whether cell i of width is within the filled part of a bar.
func (m Model) fills(i, filled, width int) bool {
	if m.settings.BarFill == "right" {
		return i >= width-filled
	}
	return i < filled
}

// ---------------------------------------------------------------- areas

// gridHit is the rows one lane landed on.
type gridHit struct {
	y, height int
	row       int // Index in Model.rows.
}

// gridArea is a complete arrangement of the lanes, before scrolling.
type gridArea struct {
	height int
	hits   []gridHit
	blocks [][2]int // Ranges of rows that scroll as a whole.
	paint  func(c *canvas)
}

// tileArea packs provider groups side by side, filling gaps in earlier rows
// with later groups that fit.
func (m Model) tileArea(groups []gridGroup, width int, now time.Time) gridArea {
	capacity := max(1, (width+gridGap)/(tileMinWidth+gridGap))
	tileWidth := (width+gridGap)/capacity - gridGap
	type strip struct {
		groups []gridGroup
		lanes  int
	}
	var strips []*strip
	for _, group := range groups {
		earliest := 0
		for lanes := range slices.Chunk(group.lanes, capacity) {
			index := earliest
			for index < len(strips) && strips[index].lanes+len(lanes) > capacity {
				index++
			}
			if index == len(strips) {
				strips = append(strips, &strip{})
			}
			part := group
			part.lanes = lanes
			strips[index].groups = append(strips[index].groups, part)
			strips[index].lanes += len(lanes)
			earliest = index + 1 // The rest of a split group stays below its start.
		}
	}
	area := gridArea{}
	lines := make([]int, len(strips)) // Where the lines of each row of tiles start.
	for i, s := range strips {
		// A row without any tiles only needs one line for the names.
		body, extra := 1, 0
		for _, group := range s.groups {
			for _, lane := range group.lanes {
				if lane.tiled() {
					body = tileHeight
				}
				extra = max(extra, lane.tileCaptions())
			}
		}
		if i > 0 {
			area.height++ // A blank row between rows of tiles.
		}
		// Heading, tiles or names, then the lines and captions.
		top := area.height
		area.height += 1 + body + extra
		area.blocks = append(area.blocks, [2]int{top, area.height})
		lines[i] = top + 1 + body
		for _, group := range s.groups {
			for _, lane := range group.lanes {
				area.hits = append(area.hits, gridHit{y: top, height: 1 + body + extra, row: lane.row})
			}
		}
	}
	area.paint = func(c *canvas) {
		for i, s := range strips {
			x, y := 0, area.blocks[i][0]
			for _, group := range s.groups {
				groupWidth := len(group.lanes)*(tileWidth+gridGap) - gridGap
				title := group.title(groupWidth)
				c.put(x, y, title, cellStyle{fg: textColor, bold: true})
				if rule := groupWidth - lipgloss.Width(title) - 1; rule > 0 {
					c.put(x+groupWidth-rule, y, strings.Repeat("─", rule), cellStyle{fg: borderColor})
				}
				for _, lane := range group.lanes {
					m.paintTile(c, x, lines[i], tileWidth, lane, now)
					x += tileWidth + gridGap
				}
			}
		}
	}
	return area
}

// tileLines are the long limits in the order they are drawn: weeks, then
// months, then model limits.
func (l gridLane) tileLines() []gridWindow {
	var weeks, months, rest []gridWindow
	for _, w := range l.long {
		switch w.label {
		case weekLabel:
			weeks = append(weeks, w)
		case monthLabel:
			months = append(months, w)
		default:
			rest = append(rest, w)
		}
	}
	return slices.Concat(weeks, months, rest)
}

// tileCaptions is how many rows a lane needs below its tile: a line and its
// caption per long limit, and the balance when the tile holds a limit.
func (l gridLane) tileCaptions() int {
	rows := 2 * len(l.long)
	if l.session != nil && l.balance != "" {
		rows++
	}
	return rows
}

// tiled reports whether a lane has a tile. One with only longer limits does
// not: an unfilled tile would read as a used-up 5-hour limit.
func (l gridLane) tiled() bool {
	return l.session != nil || l.message != "" || l.balance != ""
}

// paintTile draws a lane whose lines start at row lines, with its tile, or just
// its name, directly above them.
func (m Model) paintTile(c *canvas, x, lines, width int, lane gridLane, now time.Time) {
	pad, y, nameAt := 0, lines-tileHeight, lines-1
	if lane.tiled() {
		pad, nameAt = 1, y+1
		filled := 0
		var fill lipgloss.TerminalColor
		if lane.session != nil {
			filled, fill = m.blockFill(*lane.session, width, false, lane.stale)
		}
		for i := range width {
			color := lipgloss.TerminalColor(tileColor)
			if m.fills(i, filled, width) {
				color = fill
			}
			c.put(x+i, y, "▄", cellStyle{fg: color})
			c.put(x+i, y+1, " ", cellStyle{bg: color})
			c.put(x+i, y+2, " ", cellStyle{bg: color})
		}
	}
	inner := width - 2*pad

	// The badge may sit on the fill, so it needs the strongest text color.
	badge, badgeStyle := resetsText("", lane.resets), cellStyle{fg: textColor}
	if lane.stale {
		badge = "stale"
	}
	nameStyle := laneNameStyle(lane)
	nameStyle.bold = true
	putEnds(c, x+pad, nameAt, inner, lane.name, nameStyle, badge, badgeStyle)

	switch {
	case lane.message != "":
		c.put(x+pad, y+2, ansi.Truncate(lane.message, inner, "…"), m.messageStyle(lane))
	case lane.session == nil && lane.balance != "":
		c.put(x+pad, y+2, ansi.Truncate(lane.balance, inner, "…"), cellStyle{fg: textColor})
	case lane.session != nil:
		w := *lane.session
		style := cellStyle{fg: textColor, bold: true}
		note, noteStyle := m.resetText(w.metric.ResetAt, w.used(), now), cellStyle{fg: textColor}
		if w.blocked {
			style, note, noteStyle = cellStyle{fg: blockedTextColor}, "blocked", cellStyle{fg: blockedTextColor}
		} else if !w.known() || w.used() >= 100 {
			style = cellStyle{fg: mutedColor}
		}
		putEnds(c, x+pad, y+2, inner, strings.TrimSpace(w.label+" "+m.percentText(w)), style, note, noteStyle)
	}

	for i, w := range lane.tileLines() {
		m.paintCutLine(c, x, lines+2*i, width, w, lane.stale)
		percent := m.percentText(w)
		note := m.resetText(w.metric.ResetAt, w.used(), now)
		label := ansi.Truncate(shortScope.Replace(w.label), max(1, inner-lipgloss.Width(percent)-lipgloss.Width(note)-2), "…")
		putEnds(c, x+pad, lines+1+2*i, inner, label, m.labelStyle(w), note, longResetStyle(w))
		c.put(x+pad+lipgloss.Width(label)+1, lines+1+2*i, percent, m.percentStyle(w, lane.stale))
	}
	if lane.session != nil && lane.balance != "" {
		putEnds(c, x+pad, lines+2*len(lane.long), inner, lane.about, cellStyle{fg: mutedColor}, ansi.Truncate(lane.balance, inner, "…"), cellStyle{fg: textColor})
	}
}

// shortScope abbreviates the window in a model limit's name for tight spots,
// which includes every tile.
var shortScope = strings.NewReplacer(" weekly", " wk", " monthly", " mo")

// resetsText is a count of banked resets, or empty when there are none.
func resetsText(prefix string, count int) string {
	switch count {
	case 0:
		return ""
	case 1:
		return prefix + "1 reset"
	default:
		return fmt.Sprintf("%s%d resets", prefix, count)
	}
}

// putEnds writes left at the start and right at the end of a row, shortening
// left when both do not fit.
func putEnds(c *canvas, x, y, width int, left string, leftStyle cellStyle, right string, rightStyle cellStyle) {
	room := width
	if right != "" {
		room -= lipgloss.Width(right) + 1
		c.put(x+width-lipgloss.Width(right), y, right, rightStyle)
	}
	c.put(x, y, ansi.Truncate(left, max(0, room), "…"), leftStyle)
}

// paintCutLine draws a thin bar cut into the window's days or weeks.
func (m Model) paintCutLine(c *canvas, x, y, width int, w gridWindow, stale bool) {
	cut := map[int]bool{}
	for i := 1; i < w.parts; i++ {
		cut[(2*i*(width+1)+w.parts)/(2*w.parts)-1] = true
	}
	solid := width - len(cut)
	filled := 0
	if w.known() {
		filled = filledCells(m.displayValue(w), solid)
	}
	color := m.windowColor(w, stale, semanticPaletteFor(m.settings.ColorTheme))
	seen := 0
	for i := range width {
		if cut[i] {
			continue
		}
		style := cellStyle{fg: dimTrackColor}
		if m.fills(seen, filled, solid) {
			style.fg = color
		}
		c.put(x+i, y, "━", style)
		seen++
	}
}

// cardArea stacks one box per provider into columns, each box going to the
// column that is shortest so far.
func (m Model) cardArea(groups []gridGroup, width int, now time.Time) gridArea {
	columns := max(1, (width+gridGap)/(cardMinWidth+gridGap))
	cardWidth := (width+gridGap)/columns - gridGap
	type card struct {
		group        gridGroup
		x, y, height int
	}
	stacks, heights := make([][]card, columns), make([]int, columns)
	for _, group := range groups {
		column := slices.Index(heights, slices.Min(heights))
		next := card{group: group, x: column * (cardWidth + gridGap), y: heights[column], height: 2}
		for _, lane := range group.lanes {
			next.height += len(lane.cardRows(group.lineLabel()))
		}
		stacks[column] = append(stacks[column], next)
		heights[column] += next.height
	}
	area := gridArea{height: slices.Max(heights)}
	for row := range area.height {
		area.blocks = append(area.blocks, [2]int{row, row + 1})
	}
	for _, stack := range stacks {
		for _, card := range stack {
			y := card.y + 1
			for _, lane := range card.group.lanes {
				rows := len(lane.cardRows(card.group.lineLabel()))
				area.hits = append(area.hits, gridHit{y: y, height: rows, row: lane.row})
				y += rows
			}
		}
	}
	area.paint = func(c *canvas) {
		for _, stack := range stacks {
			for _, card := range stack {
				m.paintCard(c, card.x, card.y, cardWidth, card.height, card.group, now)
			}
		}
	}
	return area
}

// lineLabel is the long limit most accounts of a card have. It is named once
// below the card; every other limit is named where it is drawn.
func (g gridGroup) lineLabel() string {
	weeks, months := 0, 0
	for _, lane := range g.lanes {
		for _, w := range lane.long {
			switch {
			case w.label == weekLabel:
				weeks++
			case w.label == monthLabel:
				months++
			}
		}
	}
	switch {
	case weeks+months == 0:
		return ""
	case weeks >= months:
		return weekLabel
	default:
		return monthLabel
	}
}

// cardRow is one row of a lane: a limit drawn as a line, or a balance.
type cardRow struct {
	window *gridWindow
	label  string // Empty for the limit named below the card.
	text   string
}

// cardRows are the rows a lane needs. The first also holds its name, and its
// 5-hour block or whatever stands in for it.
func (l gridLane) cardRows(lineLabel string) []cardRow {
	first, named := cardRow{}, []cardRow{}
	for i := range l.long {
		if w := &l.long[i]; first.window == nil && !w.scoped && w.label == lineLabel {
			first.window = w
		} else {
			named = append(named, cardRow{window: w, label: w.label})
		}
	}
	if first.window == nil && len(named) > 0 && l.session == nil && l.message == "" && l.balance == "" {
		first, named = named[0], named[1:] // There is room for its label.
	}
	if l.session != nil && l.balance != "" {
		named = append(named, cardRow{label: l.about, text: l.balance})
	}
	return append([]cardRow{first}, named...)
}

func (m Model) paintCard(c *canvas, x, y, width, height int, group gridGroup, now time.Time) {
	border := cellStyle{fg: borderColor}
	c.put(x, y, "╭"+strings.Repeat("─", width-2)+"╮", border)
	for row := y + 1; row < y+height-1; row++ {
		c.put(x, row, "│", border)
		c.put(x+width-1, row, "│", border)
	}
	c.put(x, y+height-1, "╰"+strings.Repeat("─", width-2)+"╯", border)

	ready, known, resets := 0, 0, 0
	for _, lane := range group.lanes {
		resets += lane.resets
		if status := lane.status(); status.known {
			known++
			if status.ready {
				ready++
			}
		}
	}
	titleRoom := width - 6
	if known > 0 {
		palette := semanticPaletteFor(m.settings.ColorTheme)
		text, dot := "ready", palette.good
		if ready == 0 {
			text, dot = "none ready", palette.bad
		} else if ready < known {
			text = fmt.Sprintf("%d of %d ready", ready, known)
		}
		text += resetsText(", ", resets)
		at := x + width - 6 - len(text)
		c.put(at, y, " ● "+text+" ", cellStyle{fg: mutedColor})
		c.put(at+1, y, "●", cellStyle{fg: dot})
		titleRoom -= len(text) + 5
	}
	c.put(x+2, y, " "+group.title(titleRoom)+" ", cellStyle{fg: textColor, bold: true})

	// Name, 5-hour block, and longer limit share the width inside the border.
	inner := width - 4
	nameWidth, blockWidth := 14+(inner-44)/5, 12+(inner-44)/5
	lineAt := nameWidth + blockWidth + 1
	row, session, lineLabel := y+1, false, group.lineLabel()
	for i, lane := range group.lanes {
		session = session || lane.session != nil
		m.paintCardLane(c, x+2, row, inner, nameWidth, blockWidth, i%2 == 1, lane, lineLabel, now)
		row += len(lane.cardRows(lineLabel))
	}
	if session {
		c.put(x+2+nameWidth, y+height-1, " ■ 5h ", cellStyle{fg: mutedColor})
	}
	if lineLabel != "" {
		c.put(x+2+lineAt, y+height-1, " ━ "+lineLabel+" ", cellStyle{fg: mutedColor})
	}
}

func (m Model) paintCardLane(c *canvas, x, y, width, nameWidth, blockWidth int, second bool, lane gridLane, lineLabel string, now time.Time) {
	badge := ""
	if lane.stale {
		badge = "stale"
	}
	putEnds(c, x, y, nameWidth-1, lane.name, laneNameStyle(lane), badge, cellStyle{fg: semanticPaletteFor(m.settings.ColorTheme).warning})

	blockAt, lineAt := x+nameWidth, x+nameWidth+blockWidth+1
	rows := lane.cardRows(lineLabel)
	switch room := width - nameWidth; {
	case lane.message != "":
		c.put(blockAt, y, ansi.Truncate(" "+lane.message, room, "…"), m.messageStyle(lane))
	case lane.session != nil:
		m.paintBlock(c, blockAt, y, blockWidth, *lane.session, second, lane.stale, now)
	case lane.balance != "":
		if rows[0].window != nil {
			room = blockWidth
		}
		c.put(blockAt, y, ansi.Truncate(" "+lane.balance, room, "…"), cellStyle{fg: textColor})
	}

	percentWidth, resetWidth := 0, 0
	if m.settings.PercentVisible() {
		percentWidth = 5
	}
	if m.settings.ResetVisible() {
		resetWidth = 7
	}
	barWidth := x + width - lineAt - percentWidth - resetWidth
	for i, row := range rows {
		if row.label != "" {
			room, style := nameWidth+blockWidth, cellStyle{fg: mutedColor}
			if i == 0 {
				// Shares the row with the name.
				room -= min(nameWidth-1, lipgloss.Width(lane.name)) + 1
				if lane.stale {
					room = blockWidth
				}
			}
			if row.window != nil {
				style = m.labelStyle(*row.window)
			}
			label := row.label
			if lipgloss.Width(label) > room {
				label = ansi.Truncate(shortScope.Replace(label), room, "…")
			}
			c.put(lineAt-1-lipgloss.Width(label), y+i, label, style)
		}
		if row.text != "" {
			c.put(lineAt, y+i, ansi.Truncate(row.text, x+width-lineAt, "…"), cellStyle{fg: textColor})
		}
		if row.window == nil {
			continue
		}
		w := *row.window
		filled := 0
		if w.known() {
			filled = filledCells(m.displayValue(w), barWidth)
		}
		for cell := range barWidth {
			if m.fills(cell, filled, barWidth) {
				c.put(lineAt+cell, y+i, "━", cellStyle{fg: m.windowColor(w, lane.stale, semanticPaletteFor(m.settings.ColorTheme))})
			} else {
				c.put(lineAt+cell, y+i, "─", cellStyle{fg: dimTrackColor})
			}
		}
		percent := m.percentText(w)
		c.put(lineAt+barWidth+percentWidth-lipgloss.Width(percent), y+i, percent, m.percentStyle(w, lane.stale))
		reset := m.resetText(w.metric.ResetAt, w.used(), now)
		c.put(x+width-lipgloss.Width(reset), y+i, reset, longResetStyle(w))
	}
}

// paintBlock draws a limit as a filled block with its values on top.
func (m Model) paintBlock(c *canvas, x, y, width int, w gridWindow, second, stale bool, now time.Time) {
	filled, fill := m.blockFill(w, width, second, stale)
	for i := range width {
		color := lipgloss.TerminalColor(tileColor)
		if m.fills(i, filled, width) {
			color = fill
		}
		c.put(x+i, y, " ", cellStyle{bg: color})
	}
	if w.blocked {
		c.put(x+1, y, "blocked", cellStyle{fg: blockedTextColor})
		return
	}
	style := cellStyle{fg: textColor, bold: true}
	if !w.known() || w.used() >= 100 {
		style = cellStyle{fg: mutedColor}
	}
	putEnds(c, x+1, y, width-2, m.percentText(w), style, m.resetText(w.metric.ResetAt, w.used(), now), cellStyle{fg: textColor})
}

// ---------------------------------------------------------------- view

// gridView is the part of a grid that fits on screen, with its surroundings.
type gridView struct {
	lines             []string
	scroll, maxScroll int // The first visible block, and the last useful one.
}

// gridView lays out the selected grid within width and height. It reports
// false in the list layout, and when the terminal is too short for the grid,
// in which case the list is shown instead.
func (m Model) gridView(width, height int) (gridView, bool) {
	if len(m.rows) == 0 || width < tuiWideAt {
		return gridView{}, false
	}
	now := time.Now()
	groups := m.gridGroups()
	var area gridArea
	switch m.settings.UsageLayout {
	case storage.LayoutTiles:
		area = m.tileArea(groups, width, now)
	case storage.LayoutCards:
		area = m.cardArea(groups, width, now)
	default:
		return gridView{}, false
	}
	budget := height - lipgloss.Height(m.renderHeader(width)) - tuiFooterHeight
	if m.err != nil {
		budget -= lipgloss.Height(m.renderRefreshWarning(width, m.err))
	}

	view := gridView{lines: []string{""}}
	summary := m.gridSummary(groups, now)
	// Scrolling needs room for the tallest block and the hint below it.
	need := 1
	for _, block := range area.blocks {
		need = max(need, block[1]-block[0]+1)
	}
	need = min(need, area.height)
	if summary != "" && need+3 <= budget {
		view.lines = append(view.lines, ansi.Truncate(summary, width, "…"), "")
	}
	budget -= len(view.lines)
	if need > budget {
		return gridView{}, false
	}

	top, bottom := 0, area.height
	if area.height > budget {
		budget--
		last := len(area.blocks) - 1
		view.maxScroll = last
		for view.maxScroll > 0 && area.height-area.blocks[view.maxScroll-1][0] <= budget {
			view.maxScroll--
		}
		view.scroll = max(0, min(m.gridScroll, view.maxScroll))
		top = area.blocks[view.scroll][0]
		for i := view.scroll; i <= last && area.blocks[i][1]-top <= budget; i++ {
			bottom = area.blocks[i][1]
		}
	}
	c := canvas{width: width}
	area.paint(&c)
	view.lines = append(view.lines, c.lines()[top:bottom]...)
	if bottom-top < area.height {
		shown := map[int]bool{}
		for _, hit := range area.hits {
			if hit.y >= top && hit.y+hit.height <= bottom {
				shown[hit.row] = true
			}
		}
		view.lines = append(view.lines, tuiMutedStyle.Render(fmt.Sprintf("showing %d of %d accounts, ↑/↓ to scroll", len(shown), len(m.rows))))
	}
	return view, true
}

// scrollBy is the scroll position after a navigation key.
func (v gridView) scrollBy(key string) int {
	return moveCursor(v.scroll, v.maxScroll+1, key)
}

// usageGrid is the grid currently on screen, if any.
func (m Model) usageGrid() (gridView, bool) {
	width := tuiContentWidth(m.width)
	return m.gridView(width, m.usageListHeight(width, max(1, m.height-2)))
}

// gridSummary counts what is usable now and says what comes back next.
func (m Model) gridSummary(groups []gridGroup, now time.Time) string {
	type waiting struct {
		name    string
		resetAt int64
	}
	ready, known := 0, 0
	var next []waiting
	for _, group := range groups {
		for _, lane := range group.lanes {
			status := lane.status()
			if !status.known {
				continue
			}
			known++
			if status.ready {
				ready++
			} else if status.resetAt != nil {
				next = append(next, waiting{lane.fullName, *status.resetAt})
			}
		}
	}
	if known == 0 {
		return ""
	}
	palette := semanticPaletteFor(m.settings.ColorTheme)
	dot := lipgloss.NewStyle().Foreground(palette.good)
	if ready == 0 {
		dot = lipgloss.NewStyle().Foreground(palette.bad)
	}
	summary := dot.Render("●") + " " + tuiTitleStyle.Render(fmt.Sprintf("%d of %d ready", ready, known))
	if len(next) == 0 {
		return summary
	}
	slices.SortStableFunc(next, func(a, b waiting) int { return cmp.Compare(a.resetAt, b.resetAt) })
	parts := make([]string, 0, 3)
	for _, item := range next[:min(3, len(next))] {
		parts = append(parts, lipgloss.NewStyle().Foreground(textColor).Render(item.name)+" "+tuiMutedStyle.Render(usage.ResetCountdownText(&item.resetAt, now)))
	}
	return summary + tuiMutedStyle.Render("   next back  ") + strings.Join(parts, tuiMutedStyle.Render(" · "))
}
