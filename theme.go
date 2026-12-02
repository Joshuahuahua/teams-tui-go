package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// DefaultThemeName is the built-in theme. Its colours are the app's original palette.
const DefaultThemeName = "teamstui"

// Theme is a named set of colours. Any role missing from a theme file
// falls back to the built-in teamstui value.
type Theme struct {
	Name   string            `json:"name"`
	Colors map[string]string `json:"colors"`
}

// themeRoles lists every colour role with its teamstui default.
var themeRoles = map[string]string{
	"cyan":        "#00D7D7", // chat type icons, accents
	"yellow":      "#FFD700", // selection, favourites
	"green":       "#00D75F", // own messages
	"border":      "#00D75F", // panel and popup outlines
	"dark_gray":   "#303030", // selected row background
	"white":       "#FFFFFF", // emphasised text
	"red":         "#FF4444", // alerts, NEW separator
	"dim_gray":    "#888888", // hints, secondary text
	"unread":      "#FF8700", // sidebar line number of an unread chat
	"accent":      "#5F87FF", // channel marker and highlights
	"text":        "#E2E2E2", // popup body text
	"reply_other": "#5F87AF", // replies from others
	"reply_own":   "#5FAF87", // own replies
	"quote_bar":   "#4A90D9",
	"quote_name":  "#7EC8E3",
	"quote_text":  "#6C7A89",
	"quote_time":  "#4A5568",
	"quote_chat":  "#A0B4C8",
	"code":        "#98C379", // preformatted text
	"orange":      "#FF8700", // attachment and image names
	"deleted":     "#AF5F5F", // deleted message placeholder
}

var (
	colCyan, colYellow, colGreen, colDarkGray, colWhite, colRed, colDimGray lipgloss.Color
	colAccent, colText, colReplyOther, colReplyOwn, colBorder               lipgloss.Color
	colQuoteBar, colQuoteName, colQuoteText, colQuoteTime, colQuoteChat     lipgloss.Color
	colCode, colOrange, colUnread, colDeleted                               lipgloss.Color
)

var colourValue = regexp.MustCompile(`^(#[0-9a-fA-F]{3}|#[0-9a-fA-F]{6}|\d{1,3})$`)

// BuiltinTheme returns the default teamstui theme.
func BuiltinTheme() Theme {
	c := make(map[string]string, len(themeRoles))
	for k, v := range themeRoles {
		c[k] = v
	}
	return Theme{Name: DefaultThemeName, Colors: c}
}

// themePath resolves a theme reference to a file path.
// A value with a path separator, a leading "~", or a ".json" suffix is a path.
// Otherwise it is a name looked up in ~/.config/teams-tui-go/themes/.
func themePath(ref string) (string, error) {
	if strings.HasPrefix(ref, "~") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, strings.TrimPrefix(ref, "~")), nil
	}
	if strings.ContainsRune(ref, filepath.Separator) || strings.HasSuffix(ref, ".json") {
		return ref, nil
	}
	dir, err := GetAppDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "themes", ref+".json"), nil
}

// LoadTheme resolves ref ("" or "teamstui" is the built-in) into a full theme.
// Unknown roles and invalid colour values are reported in the returned error
// but the rest of the theme is still applied.
func LoadTheme(ref string) (Theme, error) {
	th := BuiltinTheme()
	if ref == "" || ref == DefaultThemeName {
		return th, nil
	}
	path, err := themePath(ref)
	if err != nil {
		return th, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return th, fmt.Errorf("theme %q: %w", ref, err)
	}
	var file Theme
	if err := json.Unmarshal(data, &file); err != nil {
		return th, fmt.Errorf("theme %q: %w", ref, err)
	}
	if file.Name != "" {
		th.Name = file.Name
	}
	var problems []string
	for role, val := range file.Colors {
		if _, ok := themeRoles[role]; !ok {
			problems = append(problems, "unknown colour "+role)
			continue
		}
		if !colourValue.MatchString(val) {
			problems = append(problems, fmt.Sprintf("invalid value %q for %s", val, role))
			continue
		}
		th.Colors[role] = val
	}
	if len(problems) > 0 {
		return th, fmt.Errorf("theme %q: %s", ref, strings.Join(problems, "; "))
	}
	return th, nil
}

// ApplyTheme sets the package colour variables and rebuilds the styles derived from them.
func ApplyTheme(th Theme) {
	c := func(role string) lipgloss.Color { return lipgloss.Color(th.Colors[role]) }
	colCyan, colYellow, colGreen = c("cyan"), c("yellow"), c("green")
	colDarkGray, colWhite, colRed, colDimGray = c("dark_gray"), c("white"), c("red"), c("dim_gray")
	colAccent, colText, colBorder = c("accent"), c("text"), c("border")
	colReplyOther, colReplyOwn = c("reply_other"), c("reply_own")
	colQuoteBar, colQuoteName, colQuoteText = c("quote_bar"), c("quote_name"), c("quote_text")
	colQuoteTime, colQuoteChat = c("quote_time"), c("quote_chat")
	colCode, colOrange, colUnread = c("code"), c("orange"), c("unread")
	colDeleted = c("deleted")

	normalBorder = lipgloss.NewStyle().
		BorderStyle(lipgloss.RoundedBorder()).
		BorderForeground(colBorder)
	bellBorder = lipgloss.NewStyle().
		BorderStyle(lipgloss.RoundedBorder()).
		BorderForeground(colRed).
		Foreground(colRed).
		Bold(true).
		Background(colWhite)
}

func init() { ApplyTheme(BuiltinTheme()) }

// ResolveTheme reads the configured theme reference and applies it.
// On failure the built-in theme stays in effect (or partially applies) and the error is returned.
func ResolveTheme() error {
	ref := DefaultThemeName
	if cfg := LoadConfig(); cfg != nil && cfg.Theme != nil && *cfg.Theme != "" {
		ref = *cfg.Theme
	}
	th, err := LoadTheme(ref)
	ApplyTheme(th)
	return err
}
