package main

import (
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func (m Model) openChatInfoPopup() Model {
	if _, updated, ok := m.requireSelectedChat(); !ok {
		return updated
	}
	m.app.ChatInfoPopupMode = true
	m.app.ChatInfoScroll = 0
	return m
}

func (m Model) handleChatInfoPopupKey(msg tea.KeyMsg) (Model, tea.Cmd) {
	k := m.app.Keys.ChatInfo
	switch {
	case pressed(msg, k.Close):
		m.app.ChatInfoPopupMode = false
	case pressed(msg, k.Next):
		m.app.ChatInfoScroll++
	case pressed(msg, k.Prev):
		if m.app.ChatInfoScroll > 0 {
			m.app.ChatInfoScroll--
		}
	}
	return m, nil
}

func chatTypeLabel(t string) string {
	switch t {
	case "oneOnOne":
		return "1:1"
	case "group":
		return "Group"
	case "meeting":
		return "Meeting"
	}
	return t
}

func (m Model) renderChatInfoPopup(w, h int) string {
	innerW := w - 6
	if innerW < 1 {
		innerW = 1
	}
	innerH := h - 2
	if innerH < 1 {
		innerH = 1
	}
	dim := lipgloss.NewStyle().Foreground(colDimGray)
	label := lipgloss.NewStyle().Foreground(colCyan)

	chat := m.app.GetSelectedChat()
	if chat == nil {
		return normalBorder.Padding(1, 2).Width(w - 2).Height(h).Render("No chat selected")
	}

	header := []string{
		lipgloss.NewStyle().Foreground(colYellow).Bold(true).Render(chatExportTitle(*chat)),
	}
	field := func(name, value string) {
		if value != "" {
			header = append(header, label.Render(fmt.Sprintf("%-9s", name))+" "+value)
		}
	}
	field("Type", chatTypeLabel(chat.ChatType))
	if chat.Topic != nil && *chat.Topic != "" {
		field("Topic", *chat.Topic)
	}
	if chat.LastUpdated != nil {
		field("Updated", *chat.LastUpdated)
	}
	if m.favourites[chat.ID] {
		field("Favourite", "yes")
	}
	if until, ok := m.snoozed[chat.ID]; ok {
		field("Snoozed", "until "+until.Format("Mon 15:04"))
	}
	if chat.WebURL != "" {
		field("Link", chat.WebURL)
	}

	members := make([]string, 0, len(chat.Members))
	for _, mem := range chat.Members {
		name := ""
		if mem.DisplayName != nil {
			name = *mem.DisplayName
		}
		if mem.Email != nil && *mem.Email != "" {
			if name != "" {
				name += "  "
			}
			name += dim.Render(*mem.Email)
		}
		if name != "" {
			members = append(members, name)
		}
	}
	sort.Strings(members)

	title := fmt.Sprintf("Members (%d, excluding you)", len(members))
	if len(members) == 0 {
		title = "Members"
	}
	header = append(header, "", lipgloss.NewStyle().Foreground(colYellow).Bold(true).Render(title))
	footer := dim.Render(fmt.Sprintf("%s scroll · %s close",
		slashKeys(m.app.Keys.ChatInfo.Prev, m.app.Keys.ChatInfo.Next), FormatKeys(m.app.Keys.ChatInfo.Close, "/")))

	room := innerH - len(header) - 2
	if room < 1 {
		room = 1
	}
	maxScroll := len(members) - room
	if maxScroll < 0 {
		maxScroll = 0
	}
	if m.app.ChatInfoScroll > maxScroll {
		m.app.ChatInfoScroll = maxScroll
	}
	start := m.app.ChatInfoScroll
	end := start + room
	if end > len(members) {
		end = len(members)
	}
	lines := append([]string{}, header...)
	if len(members) == 0 {
		lines = append(lines, dim.Render("No member data loaded"))
	} else {
		lines = append(lines, members[start:end]...)
	}
	lines = append(lines, "", footer)

	return lipgloss.NewStyle().
		BorderStyle(lipgloss.RoundedBorder()).
		BorderForeground(colBorder).
		Padding(1, 2).
		Width(w - 2).
		Height(h).
		Render(fitBlock(strings.Join(lines, "\n"), innerW, innerH))
}
