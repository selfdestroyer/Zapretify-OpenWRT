package tui

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/selfdestroyer/Zapretify-OpenWRT/core/dpi"
)

type serviceTarget struct {
	Name string
	URL  string
}

var serviceTargets = []serviceTarget{
	{Name: "Telegram", URL: "https://kws2.pclead.co.uk/apiws"},
	{Name: "YouTube", URL: "https://www.youtube.com/"},
	{Name: "Google Video", URL: "https://redirector.googlevideo.com/"},
	{Name: "Discord Gateway", URL: "https://gateway.discord.gg/"},
	{Name: "Discord CDN", URL: "https://cdn.discordapp.com/"},
	{Name: "RuTracker", URL: "https://rutracker.org/"},
	{Name: "NTC Party", URL: "https://ntc.party/"},
	{Name: "X / Twitter", URL: "https://x.com/"},
}

type serviceResult struct {
	Name    string        `json:"name"`
	Success bool          `json:"success"`
	Latency time.Duration `json:"latency"`
	Error   string        `json:"error,omitempty"`
}

type strategyResult struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	SuccessCount int             `json:"success_count"`
	TotalCount   int             `json:"total_count"`
	Latency      time.Duration   `json:"latency"`
	Services     []serviceResult `json:"services"`
	Error        string          `json:"error,omitempty"`
}

type strategyBenchmark struct {
	mu          sync.RWMutex
	running     bool
	current     int
	total       int
	currentName string
	results     []strategyResult
	finalists   []strategyResult
	summary     string
	cancel      context.CancelFunc
	done        chan struct{}
	statePath   string
}

type benchmarkSnapshot struct {
	Running     bool             `json:"running"`
	Current     int              `json:"current"`
	Total       int              `json:"total"`
	CurrentName string           `json:"current_name"`
	Results     []strategyResult `json:"results"`
	Finalists   []strategyResult `json:"finalists"`
	Summary     string           `json:"summary"`
}

func (b *strategyBenchmark) snapshot() benchmarkSnapshot {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return benchmarkSnapshot{
		Running:     b.running,
		Current:     b.current,
		Total:       b.total,
		CurrentName: b.currentName,
		Results:     append([]strategyResult(nil), b.results...),
		Finalists:   append([]strategyResult(nil), b.finalists...),
		Summary:     b.summary,
	}
}

func (b *strategyBenchmark) isRunning() bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.running
}

func (u *UI) startBenchmark() {
	if u.benchmark != nil && u.benchmark.isRunning() {
		return
	}
	strategies, err := dpi.Strategies()
	if err != nil {
		u.message = "Ошибка каталога: " + err.Error()
		return
	}
	values, err := u.manager.Values()
	if err != nil {
		u.message = "Ошибка конфигурации: " + err.Error()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	benchmark := &strategyBenchmark{
		running: true,
		total:   len(strategies),
		cancel:  cancel,
		done:    make(chan struct{}),
	}
	u.benchmark = benchmark
	u.selected = 0
	u.message = ""
	originalID := valueOr(values, "ZAPRETIFY_STRATEGY", dpi.DefaultStrategyID)
	go u.runBenchmark(ctx, benchmark, strategies, originalID)
}

func (u *UI) stopBenchmark(wait bool) {
	if u.benchmark == nil || !u.benchmark.isRunning() {
		return
	}
	u.benchmark.cancel()
	if wait {
		<-u.benchmark.done
	}
}

func (u *UI) runBenchmark(ctx context.Context, benchmark *strategyBenchmark, strategies []dpi.Strategy, originalID string) {
	defer func() {
		benchmark.mu.Lock()
		benchmark.running = false
		benchmark.mu.Unlock()
		_ = benchmark.persist()
		close(benchmark.done)
	}()

	wasRunning := u.manager.DaemonPID() != 0
	if wasRunning {
		if err := u.manager.Stop(); err != nil {
			benchmark.mu.Lock()
			benchmark.summary = "Не удалось остановить демон: " + err.Error()
			benchmark.mu.Unlock()
			return
		}
	}

	cancelled := false
	for i, strategy := range strategies {
		if ctx.Err() != nil {
			cancelled = true
			break
		}
		benchmark.mu.Lock()
		benchmark.current = i + 1
		benchmark.currentName = strategy.Name
		benchmark.mu.Unlock()
		_ = benchmark.persist()

		result := strategyResult{ID: strategy.ID, Name: strategy.Name, TotalCount: len(serviceTargets)}
		if err := u.manager.Save(map[string]string{"ZAPRETIFY_STRATEGY": strategy.ID}); err != nil {
			result.Error = "сохранение: " + err.Error()
		} else if err := u.manager.Start(); err != nil {
			result.Error = "запуск: " + err.Error()
		} else if !sleepContext(ctx, 900*time.Millisecond) {
			result.Error = "отменено"
		} else if u.manager.DaemonPID() == 0 || u.manager.NFQWSPID() == 0 {
			result.Error = "демон или nfqws не запустился"
		} else {
			result.Services = probeServices(ctx, 6*time.Second)
			var totalLatency time.Duration
			for _, service := range result.Services {
				if service.Success {
					result.SuccessCount++
					totalLatency += service.Latency
				}
			}
			if result.SuccessCount > 0 {
				result.Latency = totalLatency / time.Duration(result.SuccessCount)
			}
		}
		if err := u.manager.Stop(); err != nil && result.Error == "" {
			result.Error = "остановка: " + err.Error()
		}
		if ctx.Err() != nil {
			result.SuccessCount = 0
		}
		benchmark.mu.Lock()
		benchmark.results = append(benchmark.results, result)
		benchmark.mu.Unlock()
		_ = benchmark.persist()
	}
	cancelled = cancelled || ctx.Err() != nil

	var finalists []strategyResult
	if !cancelled {
		benchmark.mu.RLock()
		finalists = append(finalists, benchmark.results...)
		benchmark.mu.RUnlock()
		rankStrategyResults(finalists)
		for i := 0; i < len(finalists); {
			if finalists[i].SuccessCount == 0 {
				finalists = finalists[:i]
				break
			}
			i++
		}
		if len(finalists) > 5 {
			finalists = finalists[:5]
		}
	}

	summary := ""
	if err := u.manager.Save(map[string]string{"ZAPRETIFY_STRATEGY": originalID}); err != nil {
		summary = "Ошибка восстановления конфигурации: " + err.Error()
	} else {
		_ = u.manager.Stop()
		if err := u.manager.Start(); err != nil {
			summary = "Исходная стратегия восстановлена, но демон не запустился: " + err.Error()
		}
	}
	if summary == "" {
		switch {
		case cancelled:
			summary = "Подбор отменён. Исходная стратегия восстановлена, демон запущен."
		case len(finalists) == 0:
			summary = "Рабочих стратегий не найдено. Исходная восстановлена, демон запущен."
		default:
			summary = fmt.Sprintf("Подбор завершён: %d финалистов. Исходная стратегия активна — выберите лучшую ниже.", len(finalists))
		}
	}
	benchmark.mu.Lock()
	benchmark.finalists = finalists
	benchmark.summary = summary
	benchmark.mu.Unlock()
}

func rankStrategyResults(results []strategyResult) {
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].SuccessCount != results[j].SuccessCount {
			return results[i].SuccessCount > results[j].SuccessCount
		}
		if results[i].SuccessCount == 0 {
			return false
		}
		return results[i].Latency < results[j].Latency
	})
}

func sleepContext(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func probeServices(parent context.Context, timeout time.Duration) []serviceResult {
	results := make([]serviceResult, len(serviceTargets))
	var wait sync.WaitGroup
	for i, target := range serviceTargets {
		wait.Add(1)
		go func() {
			defer wait.Done()
			results[i] = probeService(parent, target, timeout)
		}()
	}
	wait.Wait()
	return results
}

func probeService(parent context.Context, target serviceTarget, timeout time.Duration) serviceResult {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	started := time.Now()
	result := serviceResult{Name: target.Name}
	transport := &http.Transport{
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: true}, //nolint:gosec -- reachability test, not credential exchange
		DisableKeepAlives: true,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.URL, nil)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 Zapretify-OpenWrt/0.1.2")
	response, err := client.Do(req)
	result.Latency = time.Since(started)
	if err != nil {
		if ctx.Err() != nil {
			result.Error = "таймаут"
		} else {
			result.Error = "нет TLS/HTTP-ответа"
		}
		return result
	}
	defer response.Body.Close()
	result.Success = response.StatusCode > 0 && response.StatusCode < 500
	if !result.Success {
		result.Error = fmt.Sprintf("HTTP %d", response.StatusCode)
	}
	return result
}

type cloudflareProbe struct {
	Success bool
	Latency time.Duration
	Message string
	Error   string
}

func probeTelegram(parent context.Context, timeout time.Duration) cloudflareProbe {
	result := probeService(parent, serviceTargets[0], timeout)
	probe := cloudflareProbe{Success: result.Success, Latency: result.Latency, Error: result.Error}
	if result.Success {
		probe.Message = fmt.Sprintf("Telegram маршрут доступен (%.0f мс)", float64(result.Latency.Microseconds())/1000)
	} else {
		probe.Message = "Telegram недоступен: " + result.Error
	}
	return probe
}

func strategyDisplayName(id string) string {
	strategy, err := dpi.FindStrategy(id)
	if err != nil {
		return id + " (неизвестная)"
	}
	return strategy.Name
}

func (u *UI) strategyItems() ([]dpi.Strategy, error) {
	return dpi.Strategies()
}

func (u *UI) applyStrategy(id, name string) {
	if err := u.manager.Save(map[string]string{"ZAPRETIFY_STRATEGY": id}); err != nil {
		u.message = "Ошибка сохранения: " + err.Error()
		return
	}
	if u.manager.DaemonPID() != 0 {
		if err := u.manager.Restart(); err != nil {
			u.message = "Стратегия сохранена, но перезапуск не удался: " + err.Error()
			return
		}
		u.message = "Применена стратегия " + name
	} else {
		u.message = "Выбрана стратегия " + name + ". Она применится при запуске."
	}
}

func (u *UI) updateStrategies() {
	if u.benchmark != nil && u.benchmark.isRunning() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()
	summary, err := dpi.UpdateStrategies(ctx, dpi.StrategiesDir())
	if err != nil {
		u.message = "Обновление стратегий не выполнено: " + err.Error()
		return
	}
	message := "Обновление стратегий: " + summary.String()
	u.benchmark = nil
	u.selected = 0
	values, _ := u.manager.Values()
	activeID := valueOr(values, "ZAPRETIFY_STRATEGY", dpi.DefaultStrategyID)
	if _, err := dpi.FindStrategy(activeID); err != nil {
		if saveErr := u.manager.Save(map[string]string{"ZAPRETIFY_STRATEGY": dpi.DefaultStrategyID}); saveErr != nil {
			u.message = message + "; не удалось восстановить проверенную стратегию: " + saveErr.Error()
			return
		}
		message += "; активная стратегия удалена из каталога, восстановлена проверенная"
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

func (u *UI) handleStrategies() {
	if u.benchmark != nil && u.benchmark.isRunning() {
		return
	}
	if u.benchmark != nil {
		snapshot := u.benchmark.snapshot()
		if len(snapshot.Finalists) > 0 {
			if u.selected == len(snapshot.Finalists) {
				u.benchmark = nil
				u.selected = 0
				return
			}
			choice := snapshot.Finalists[u.selected]
			u.applyStrategy(choice.ID, choice.Name)
			return
		}
	}
	strategies, err := u.strategyItems()
	if err != nil {
		u.message = "Ошибка каталога: " + err.Error()
		return
	}
	switch {
	case u.selected == 0:
		u.startBenchmark()
	case u.selected == 1:
		u.updateStrategies()
	case u.selected == len(strategies)+2:
		u.screen = mainScreen
		u.selected = 0
	default:
		strategy := strategies[u.selected-2]
		u.applyStrategy(strategy.ID, strategy.Name)
	}
}

func (u *UI) renderStrategies() {
	strategies, err := u.strategyItems()
	if err != nil {
		fmt.Printf("Каталог недоступен: %v\n", err)
		return
	}
	values, _ := u.manager.Values()
	activeID := valueOr(values, "ZAPRETIFY_STRATEGY", dpi.DefaultStrategyID)
	fmt.Print("\x1b[1mСтратегии DPI\x1b[0m\n\n")
	fmt.Printf("Текущая: %s\n", strategyDisplayName(activeID))
	fmt.Printf("Проверка: %d сервисов; рейтинг — доступность, затем средняя задержка\n", len(serviceTargets))
	fmt.Printf("Каталог: Flowseal · U или пункт ниже — обновить\n\n")

	if u.benchmark != nil {
		snapshot := u.benchmark.snapshot()
		if !snapshot.Running && len(snapshot.Finalists) > 0 {
			u.renderFinalists(snapshot, activeID)
			return
		}
		if snapshot.Running {
			fmt.Printf("\x1b[36mПроверка %d/%d: %s\x1b[0m\n", snapshot.Current, snapshot.Total, snapshot.CurrentName)
			fmt.Print("Сервисы проверяются параллельно. Q — отменить и восстановить.\n\n")
		} else if snapshot.Summary != "" {
			fmt.Printf("\x1b[33m%s\x1b[0m\n\n", snapshot.Summary)
		}
		if len(snapshot.Results) > 0 {
			results := append([]strategyResult(nil), snapshot.Results...)
			rankStrategyResults(results)
			limit := len(results)
			if limit > 8 {
				limit = 8
			}
			for _, result := range results[:limit] {
				if result.Error != "" {
					fmt.Printf("  × %-28s %s\n", result.Name, result.Error)
				} else {
					fmt.Printf("  %-30s %d/%d · %.0f мс\n", result.Name, result.SuccessCount, result.TotalCount, float64(result.Latency.Microseconds())/1000)
				}
			}
			fmt.Println()
		}
		if snapshot.Running {
			return
		}
	}

	total := len(strategies) + 3
	start := 0
	if u.selected >= 12 {
		start = u.selected - 11
	}
	end := start + 13
	if end > total {
		end = total
		start = end - 13
		if start < 0 {
			start = 0
		}
	}
	for index := start; index < end; index++ {
		label := ""
		switch {
		case index == 0:
			label = "Подобрать автоматически"
		case index == 1:
			label = "Обновить стратегии из Flowseal"
		case index == total-1:
			label = "Назад"
		default:
			strategy := strategies[index-2]
			label = strategy.Name
			if strategy.ID == activeID {
				label += "  [активна]"
			}
		}
		if index == u.selected {
			fmt.Printf("\x1b[36m › %s\x1b[0m\n", label)
		} else {
			fmt.Printf("   %s\n", label)
		}
	}
	if start > 0 {
		fmt.Printf("   … ещё %d выше\n", start)
	}
	if end < total {
		fmt.Printf("   … ещё %d ниже\n", total-end)
	}
	u.renderMessage()
	fmt.Print("\nEnter — выбрать · U — обновить каталог · Q — назад\n")
}

func (u *UI) renderFinalists(snapshot benchmarkSnapshot, activeID string) {
	fmt.Printf("\x1b[33m%s\x1b[0m\n\n", snapshot.Summary)
	for i, result := range snapshot.Finalists {
		marker := "  "
		if i == u.selected {
			marker = "\x1b[36m ›\x1b[0m"
		}
		active := ""
		if result.ID == activeID {
			active = " [активна]"
		}
		fmt.Printf("%s %d. %s%s — %d/%d, %.0f мс\n", marker, i+1, result.Name, active, result.SuccessCount, result.TotalCount, float64(result.Latency.Microseconds())/1000)
		var opened, failed []string
		for _, service := range result.Services {
			if service.Success {
				opened = append(opened, service.Name)
			} else {
				failed = append(failed, service.Name)
			}
		}
		fmt.Printf("     ✓ Открывается: %s\n", strings.Join(opened, ", "))
		fmt.Printf("     × Не открывается: %s\n", strings.Join(failed, ", "))
	}
	marker := "  "
	if u.selected == len(snapshot.Finalists) {
		marker = "\x1b[36m ›\x1b[0m"
	}
	fmt.Printf("%s Вернуться ко всем стратегиям\n", marker)
	u.renderMessage()
	fmt.Print("\nEnter — применить выбранную · Q — назад\n")
}
