package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/selfdestroyer/Zapretify-OpenWRT/core/lists"
)

const telegramDomain = "pclead.co.uk"

func (u *UI) listsDir() string {
	values, err := u.manager.Values()
	if err != nil {
		return lists.DefaultDir
	}
	return valueOr(values, "ZAPRETIFY_LISTS_DIR", lists.DefaultDir)
}

func (u *UI) checkTelegram() {
	probe := probeTelegram(context.Background(), 12*time.Second)
	u.message = probe.Message
	u.telegramFix = false
	if probe.Success {
		return
	}
	entries, err := lists.Entries(u.listsDir(), "list-general-user.txt")
	if err == nil {
		for _, entry := range entries {
			if strings.EqualFold(entry, telegramDomain) {
				return
			}
		}
	}
	u.telegramFix = true
	u.message += ". Домен отсутствует в «Моих сайтах»"
}

func (u *UI) addTelegramDomain() {
	u.telegramFix = false
	if err := lists.Add(u.listsDir(), "list-general-user.txt", telegramDomain); err != nil && !strings.Contains(err.Error(), "уже есть") {
		u.message = "Не удалось добавить домен: " + err.Error()
		return
	}
	if u.manager.DaemonPID() != 0 {
		if err := u.manager.Restart(); err != nil {
			u.message = "Домен добавлен, но перезапуск не удался: " + err.Error()
			return
		}
	}
	u.message = telegramDomain + " добавлен в «Мои сайты», демон перезапущен"
}

func (u *UI) handleLists() {
	if u.selected < 0 || u.selected >= len(lists.Tabs) {
		return
	}
	tab := lists.Tabs[u.selected]
	if !tab.User {
		u.message = "Базовый список обновляется клавишей U и доступен только для просмотра"
		return
	}
	value, ok := readInput("Добавить в «"+tab.Title+"»", "")
	if !ok || strings.TrimSpace(value) == "" {
		u.message = "Добавление отменено"
		return
	}
	if err := lists.Add(u.listsDir(), tab.Filename, value); err != nil {
		u.message = "Ошибка: " + err.Error()
		return
	}
	u.telegramFix = false
	if u.manager.DaemonPID() != 0 {
		if err := u.manager.Restart(); err != nil {
			u.message = "Запись добавлена, но перезапуск не удался: " + err.Error()
			return
		}
	}
	u.message = "Добавлено в «" + tab.Title + "», демон перезапущен"
}

func (u *UI) updateLists() {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	summary, updateErr := lists.Update(ctx, u.listsDir())
	message := "Обновление списков: " + summary.String()
	if updateErr != nil {
		u.message = message + ". Часть файлов не загружена"
		return
	}
	if u.manager.DaemonPID() != 0 {
		if err := u.manager.Restart(); err != nil {
			u.message = message + ", но перезапуск не удался: " + err.Error()
			return
		}
		u.message = message + ", демон перезапущен"
		return
	}
	u.message = message
}

func (u *UI) cycleIPSetMode() {
	dir := u.listsDir()
	mode := lists.NextMode(dir)
	if err := lists.SetMode(dir, mode); err != nil {
		u.message = "Ошибка IPSet: " + err.Error()
		return
	}
	if u.manager.DaemonPID() != 0 {
		if err := u.manager.Restart(); err != nil {
			u.message = "Режим сохранён, но перезапуск не удался: " + err.Error()
			return
		}
	}
	u.message = "IPSet: " + mode + ", демон перезапущен"
}

func (u *UI) renderLists() {
	dir := u.listsDir()
	if err := lists.Ensure(dir); err != nil {
		fmt.Printf("Списки недоступны: %v\n", err)
		return
	}
	fmt.Print("\x1b[1mСписки доменов и IPSet\x1b[0m\n\n")
	fmt.Printf("IPSet: %s (none — выключен, loaded — база, any — все IP)\n", lists.Mode(dir))
	fmt.Printf("Папка: %s\n\n", dir)
	for i, tab := range lists.Tabs {
		label := fmt.Sprintf("%s %d", tab.Title, lists.Count(dir, tab.Filename))
		if tab.User {
			label += " · добавить"
		}
		if i == u.selected {
			fmt.Printf("\x1b[36m › %s\x1b[0m\n", label)
		} else {
			fmt.Printf("   %s\n", label)
		}
	}
	if u.selected >= 0 && u.selected < len(lists.Tabs) {
		tab := lists.Tabs[u.selected]
		entries, err := lists.Entries(dir, tab.Filename)
		fmt.Printf("\n\x1b[1m%s — первые записи\x1b[0m\n", tab.Title)
		if err != nil {
			fmt.Printf("Ошибка чтения: %v\n", err)
		} else if len(entries) == 0 {
			fmt.Println("  (пусто)")
		} else {
			limit := len(entries)
			if limit > 6 {
				limit = 6
			}
			for _, entry := range entries[:limit] {
				fmt.Printf("  %s\n", entry)
			}
			if len(entries) > limit {
				fmt.Printf("  … ещё %d\n", len(entries)-limit)
			}
		}
	}
	u.renderMessage()
	fmt.Print("\n↑/↓ — вкладки · Enter — добавить в свой список · U — обновить списки и IPSet · I — вкл/выкл/все IP · Q — назад\n")
}
