package tui

import "testing"

func TestNormalizeHotkey(t *testing.T) {
	tests := map[rune]string{
		'q': "q", 'Q': "q", 'й': "q", 'Й': "q",
		'u': "u", 'г': "u", 'Г': "u",
		'i': "i", 'ш': "i", 'Ш': "i",
		'a': "a", 'ф': "a", 'Ф': "a",
		'r': "r", 'к': "r", 'К': "r",
		'j': "j", 'о': "j", 'О': "j",
		'k': "k", 'л': "k", 'Л': "k",
	}
	for input, want := range tests {
		if got := normalizeHotkey(input); got != want {
			t.Errorf("normalizeHotkey(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestQNavigation(t *testing.T) {
	for _, screen := range []screen{logsScreen, settingsScreen, strategiesScreen, listsScreen} {
		ui := &UI{screen: screen, selected: 3}
		if quit := ui.handleKey(normalizeHotkey('й')); quit {
			t.Errorf("screen %v: Q quit UI instead of returning to main menu", screen)
		}
		if ui.screen != mainScreen || ui.selected != 0 {
			t.Errorf("screen %v: Q did not reset navigation", screen)
		}
	}
	ui := &UI{screen: mainScreen}
	if quit := ui.handleKey(normalizeHotkey('Й')); !quit {
		t.Error("Q on main screen did not quit UI")
	}
}

func TestTelegramLinkReturnsToSettings(t *testing.T) {
	ui := &UI{screen: telegramLinkScreen}
	if quit := ui.handleKey(normalizeHotkey('й')); quit {
		t.Fatal("Q on Telegram link screen quit UI")
	}
	if ui.screen != settingsScreen || ui.selected != 5 {
		t.Fatalf("Q returned to screen %v, selection %d", ui.screen, ui.selected)
	}
}
