package tui

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/selfdestroyer/Zapretify-OpenWRT/core/lists"
)

type screen int

const (
	mainScreen screen = iota
	logsScreen
	settingsScreen
	telegramLinkScreen
	strategiesScreen
	listsScreen
)

type UI struct {
	manager      *Manager
	version      string
	screen       screen
	selected     int
	message      string
	revealSecret bool
	telegramFix  bool
	benchmark    *strategyBenchmark
}

func Run(version string) error {
	manager, err := NewManager()
	if err != nil {
		return err
	}
	restore, err := makeRawTerminal()
	if err != nil {
		return err
	}
	defer restore()
	fmt.Print("\x1b[?1049h\x1b[?25l")
	defer fmt.Print("\x1b[?25h\x1b[?1049l")

	ui := &UI{manager: manager, version: version}
	ui.render()
	for {
		if ui.benchmark != nil && ui.benchmark.isRunning() {
			ready, err := waitInput(200 * time.Millisecond)
			if err != nil {
				ui.stopBenchmark(true)
				return err
			}
			if !ready {
				ui.render()
				continue
			}
		}
		key, err := readKey()
		if err != nil {
			ui.stopBenchmark(true)
			return err
		}
		if key == "ctrl-c" {
			ui.stopBenchmark(true)
			return nil
		}
		if ui.handleKey(key) {
			ui.stopBenchmark(true)
			return nil
		}
		ui.render()
	}
}

func (u *UI) handleKey(key string) bool {
	if key == "q" {
		if u.benchmark != nil && u.benchmark.isRunning() {
			u.stopBenchmark(false)
			return false
		}
		if u.screen == telegramLinkScreen {
			u.screen = settingsScreen
			u.selected = 5
			return false
		}
		if u.screen == mainScreen {
			return true
		}
		u.screen = mainScreen
		u.selected = 0
		return false
	}
	if key == "a" && u.telegramFix {
		u.addTelegramDomain()
		return false
	}
	if u.screen == listsScreen {
		if key == "u" {
			u.updateLists()
			return false
		}
		if key == "i" {
			u.cycleIPSetMode()
			return false
		}
	}
	if u.screen == strategiesScreen && key == "u" && (u.benchmark == nil || !u.benchmark.isRunning()) {
		u.updateStrategies()
		return false
	}
	if key == "r" && u.screen == mainScreen {
		u.message = "Состояние обновлено"
		return false
	}
	if key == "up" || key == "k" {
		u.moveSelection(-1)
		return false
	}
	if key == "down" || key == "j" {
		u.moveSelection(1)
		return false
	}
	if key != "enter" {
		return false
	}
	if u.screen == mainScreen && u.selected == len(u.mainItems())-1 {
		return true
	}

	switch u.screen {
	case logsScreen:
		u.screen = mainScreen
		u.selected = 0
	case telegramLinkScreen:
		u.screen = settingsScreen
		u.selected = 5
	case settingsScreen:
		u.handleSettings()
	case strategiesScreen:
		u.handleStrategies()
	case listsScreen:
		u.handleLists()
	default:
		u.handleMain()
	}
	return false
}

func (u *UI) moveSelection(delta int) {
	if u.benchmark != nil && u.benchmark.isRunning() {
		return
	}
	if u.screen == telegramLinkScreen {
		return
	}
	count := len(u.mainItems())
	if u.screen == settingsScreen {
		count = 7
	}
	if u.screen == listsScreen {
		count = len(lists.Tabs)
	}
	if u.screen == strategiesScreen {
		if u.benchmark != nil && len(u.benchmark.snapshot().Finalists) > 0 {
			count = len(u.benchmark.snapshot().Finalists) + 1
		} else if strategies, err := u.strategyItems(); err == nil {
			count = len(strategies) + 3
		}
	}
	if u.screen == logsScreen {
		u.screen = mainScreen
		u.selected = 0
		return
	}
	u.selected = (u.selected + delta + count) % count
}

func (u *UI) mainItems() []string {
	toggle := "Запустить Zapretify"
	if u.manager.DaemonPID() != 0 {
		toggle = "Остановить Zapretify"
	}
	return []string{
		toggle,
		"Перезапустить",
		"Проверить Telegram",
		"Стратегии DPI",
		"Списки и IPSet",
		"Журнал событий",
		"Настройки Telegram",
		"Обновить состояние",
		"Выход",
	}
}

func (u *UI) handleMain() {
	switch u.selected {
	case 0:
		if u.manager.DaemonPID() != 0 {
			u.message = actionResult("Zapretify остановлен", u.manager.Stop())
		} else {
			u.message = actionResult("Zapretify запущен", u.manager.Start())
		}
	case 1:
		u.message = actionResult("Zapretify перезапущен", u.manager.Restart())
	case 2:
		u.checkTelegram()
	case 3:
		u.screen = strategiesScreen
		u.selected = 0
	case 4:
		u.screen = listsScreen
		u.selected = 0
	case 5:
		u.screen = logsScreen
	case 6:
		u.screen = settingsScreen
		u.selected = 0
	case 7:
		u.message = "Состояние обновлено"
	}
}

func (u *UI) handleSettings() {
	switch u.selected {
	case 0:
		u.editValue("ZAPRETIFY_LISTEN_ADDR", "LAN-адрес", false, func(value string) error {
			if net.ParseIP(value) == nil {
				return fmt.Errorf("нужен корректный IP-адрес")
			}
			return nil
		})
	case 1:
		u.editValue("ZAPRETIFY_PORT", "Порт", false, func(value string) error {
			port, err := strconv.Atoi(value)
			if err != nil || port < 1 || port > 65535 {
				return fmt.Errorf("порт должен быть от 1 до 65535")
			}
			return nil
		})
	case 2:
		u.editValue("ZAPRETIFY_CF_IPV4", "Cloudflare IPv4 (пусто = DNS)", true, func(value string) error {
			if value == "" {
				return nil
			}
			ip := net.ParseIP(value)
			if ip == nil || ip.To4() == nil {
				return fmt.Errorf("нужен корректный IPv4 или пустая строка")
			}
			return nil
		})
	case 3:
		u.revealSecret = !u.revealSecret
	case 4:
		wasRunning := u.manager.DaemonPID() != 0
		secret, err := NewSecret()
		if err == nil {
			err = u.manager.Save(map[string]string{"ZAPRETIFY_SECRET": secret})
		}
		if err == nil && wasRunning {
			err = u.manager.Restart()
		}
		if err != nil {
			u.message = "Ошибка: " + err.Error()
		} else {
			u.revealSecret = true
			u.message = "Секрет изменён, ссылка обновлена. Обновите профиль Telegram"
			if wasRunning {
				u.message += ". Демон перезапущен"
			}
		}
	case 5:
		u.screen = telegramLinkScreen
		u.selected = 0
	case 6:
		u.screen = mainScreen
		u.selected = 0
	}
}

func (u *UI) editValue(key, title string, allowEmpty bool, validate func(string) error) {
	values, err := u.manager.Values()
	if err != nil {
		u.message = "Ошибка: " + err.Error()
		return
	}
	value, ok := readInput(title, values[key])
	if !ok || (!allowEmpty && value == "") {
		u.message = "Изменение отменено"
		return
	}
	if err := validate(value); err != nil {
		u.message = "Ошибка: " + err.Error()
		return
	}
	if err := u.manager.Save(map[string]string{key: value}); err != nil {
		u.message = "Ошибка сохранения: " + err.Error()
		return
	}
	u.message = "Сохранено. Для применения перезапустите Zapretify"
}

func (u *UI) render() {
	fmt.Print("\x1b[H\x1b[2J")
	fmt.Printf("\x1b[1mZapretify for OpenWrt v%s\x1b[0m\n\n", u.version)
	switch u.screen {
	case logsScreen:
		u.renderLogs()
	case settingsScreen:
		u.renderSettings()
	case telegramLinkScreen:
		u.renderTelegramLink()
	case strategiesScreen:
		u.renderStrategies()
	case listsScreen:
		u.renderLists()
	default:
		u.renderMain()
	}
}

func (u *UI) renderMain() {
	values, err := u.manager.Values()
	if err != nil {
		u.message = "Ошибка конфигурации: " + err.Error()
		values = map[string]string{}
	}
	daemonPID := u.manager.DaemonPID()
	if daemonPID != 0 {
		fmt.Printf("Демон:        \x1b[32mработает\x1b[0m (PID %d)\n", daemonPID)
	} else {
		fmt.Print("Демон:        \x1b[31mостановлен\x1b[0m\n")
	}
	if enabled(valueOr(values, "ZAPRETIFY_DPI", "1")) {
		if pid := u.manager.NFQWSPID(); pid != 0 {
			fmt.Printf("DPI-обход:    \x1b[32mработает\x1b[0m (nfqws PID %d)\n", pid)
		} else {
			fmt.Print("DPI-обход:    \x1b[33mожидает запуска\x1b[0m\n")
		}
	} else {
		fmt.Print("DPI-обход:    выключен\n")
	}
	fmt.Printf("Telegram:     %s:%s\n", valueOr(values, "ZAPRETIFY_LISTEN_ADDR", "0.0.0.0"), valueOr(values, "ZAPRETIFY_PORT", "1443"))
	fmt.Printf("Стратегия:    %s\n", strategyDisplayName(valueOr(values, "ZAPRETIFY_STRATEGY", "working")))
	fmt.Printf("Cloudflare:   %s\n", valueOr(values, "ZAPRETIFY_CF_IPV4", "автоматически через DNS"))
	fmt.Printf("Конфиг:       %s\n\n", u.manager.ConfigPath)

	for i, item := range u.mainItems() {
		if i == u.selected {
			fmt.Printf("\x1b[36m › %s\x1b[0m\n", item)
		} else {
			fmt.Printf("   %s\n", item)
		}
	}
	u.renderMessage()
	if u.telegramFix {
		fmt.Printf("\n\x1b[36mA — добавить %s в «Мои сайты» и перезапустить\x1b[0m\n", telegramDomain)
	}
	fmt.Print("\nСтрелки/J/K — навигация · Enter — выбрать · R — обновить · Q — выход\n")
}

func (u *UI) renderLogs() {
	fmt.Print("\x1b[1mЖурнал событий\x1b[0m — последние 24 строки\n\n")
	values, _ := u.manager.Values()
	lines, err := tailLines(valueOr(values, "ZAPRETIFY_LOG", "/tmp/zapretify-openwrt.log"), 24)
	if err != nil {
		fmt.Printf("Журнал недоступен: %v\n", err)
	} else if len(lines) == 0 {
		fmt.Print("Журнал пока пуст\n")
	} else {
		for _, line := range lines {
			fmt.Println(line)
		}
	}
	u.renderMessage()
	fmt.Print("\nEnter/Q — назад\n")
}

func (u *UI) renderSettings() {
	values, err := u.manager.Values()
	if err != nil {
		u.message = "Ошибка конфигурации: " + err.Error()
	}
	secret := "******** — показать"
	if u.revealSecret {
		secret = valueOr(values, "ZAPRETIFY_SECRET", "не задан") + " — скрыть"
	}
	items := []string{
		"LAN-адрес:       " + valueOr(values, "ZAPRETIFY_LISTEN_ADDR", "0.0.0.0"),
		"Порт:            " + valueOr(values, "ZAPRETIFY_PORT", "1443"),
		"Cloudflare IPv4: " + valueOr(values, "ZAPRETIFY_CF_IPV4", "DNS"),
		"Секрет:          " + secret,
		"Сгенерировать новый секрет",
		"Сформировать ссылку для подключения",
		"Назад",
	}
	fmt.Print("\x1b[1mНастройки Telegram\x1b[0m\n\n")
	for i, item := range items {
		if i == u.selected {
			fmt.Printf("\x1b[36m › %s\x1b[0m\n", item)
		} else {
			fmt.Printf("   %s\n", item)
		}
	}
	fmt.Print("\nПосле изменения адреса, порта или Cloudflare IP нужен перезапуск.\n")
	fmt.Print("Новый секрет применяется сразу: работающий демон перезапускается автоматически.\n")
	u.renderMessage()
	fmt.Print("\nEnter — выбрать · Q — назад\n")
}

func (u *UI) renderTelegramLink() {
	values, err := u.manager.Values()
	if err != nil {
		fmt.Printf("Ошибка конфигурации: %v\n", err)
	} else {
		link, httpsLink, linkErr := TelegramLinks(values)
		if linkErr != nil {
			fmt.Printf("Не удалось сформировать ссылку: %v\n", linkErr)
		} else {
			fmt.Print("\x1b[1mПодключение Telegram-прокси\x1b[0m\n\n")
			fmt.Print("Основная ссылка (выделите и скопируйте):\n\n")
			fmt.Printf("%s\n\n", link)
			fmt.Print("Для открытия через браузер:\n\n")
			fmt.Printf("%s\n\n", httpsLink)
			fmt.Print("\x1b[33mСсылка содержит секрет. Не публикуйте её и передавайте только доверенным устройствам.\x1b[0m\n")
		}
	}
	u.renderMessage()
	fmt.Print("\nEnter/Q — назад к настройкам Telegram\n")
}

func (u *UI) renderMessage() {
	if u.message != "" {
		fmt.Printf("\n\x1b[33m%s\x1b[0m\n", u.message)
	}
}

func readKey() (string, error) {
	var buffer [1]byte
	if _, err := os.Stdin.Read(buffer[:]); err != nil {
		return "", err
	}
	switch buffer[0] {
	case 3:
		return "ctrl-c", nil
	case 10, 13:
		return "enter", nil
	case 27:
		var sequence [2]byte
		for i := range sequence {
			if _, err := os.Stdin.Read(sequence[i : i+1]); err != nil {
				return "", err
			}
		}
		if sequence[0] == '[' {
			switch sequence[1] {
			case 'A':
				return "up", nil
			case 'B':
				return "down", nil
			}
		}
		return "", nil
	default:
		key := rune(buffer[0])
		if buffer[0] >= utf8.RuneSelf {
			encoded := []byte{buffer[0]}
			for len(encoded) < utf8.UTFMax && !utf8.FullRune(encoded) {
				if _, err := os.Stdin.Read(buffer[:]); err != nil {
					return "", err
				}
				encoded = append(encoded, buffer[0])
			}
			key, _ = utf8.DecodeRune(encoded)
		}
		return normalizeHotkey(key), nil
	}
}

func normalizeHotkey(key rune) string {
	switch key {
	case 'й', 'Й':
		key = 'q'
	case 'г', 'Г':
		key = 'u'
	case 'ш', 'Ш':
		key = 'i'
	case 'ф', 'Ф':
		key = 'a'
	case 'к', 'К':
		key = 'r'
	case 'о', 'О':
		key = 'j'
	case 'л', 'Л':
		key = 'k'
	}
	return strings.ToLower(string(key))
}

func readInput(title, initial string) (string, bool) {
	fmt.Printf("\x1b[H\x1b[2J\x1b[?25h\x1b[1m%s\x1b[0m\n\n", title)
	fmt.Print("Введите значение и нажмите Enter. Esc — отмена.\n\n")
	fmt.Printf(" › %s", initial)
	value := []byte(initial)
	var one [1]byte
	for {
		if _, err := os.Stdin.Read(one[:]); err != nil {
			return "", false
		}
		switch one[0] {
		case 3, 27:
			return "", false
		case 10, 13:
			fmt.Print("\n\x1b[?25l")
			return string(value), true
		case 8, 127:
			if len(value) > 0 {
				value = value[:len(value)-1]
				fmt.Print("\b \b")
			}
		default:
			if one[0] >= 32 && one[0] <= 126 {
				value = append(value, one[0])
				fmt.Print(string(one[0]))
			}
		}
	}
}

func enabled(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func actionResult(success string, err error) string {
	if err != nil {
		return "Ошибка: " + err.Error()
	}
	return success
}

func tailLines(path string, limit int) ([]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	const maxRead = int64(256 * 1024)
	start := int64(0)
	if info.Size() > maxRead {
		start = info.Size() - maxRead
	}
	if _, err := file.Seek(start, 0); err != nil {
		return nil, err
	}
	buffer := make([]byte, info.Size()-start)
	read := 0
	for read < len(buffer) {
		n, err := file.Read(buffer[read:])
		read += n
		if err != nil {
			break
		}
	}
	lines := strings.Split(strings.ReplaceAll(string(buffer[:read]), "\r", ""), "\n")
	if start > 0 && len(lines) > 0 {
		lines = lines[1:]
	}
	result := make([]string, 0, limit)
	for i := len(lines) - 1; i >= 0 && len(result) < limit; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			result = append(result, lines[i])
		}
	}
	for left, right := 0, len(result)-1; left < right; left, right = left+1, right-1 {
		result[left], result[right] = result[right], result[left]
	}
	return result, nil
}
