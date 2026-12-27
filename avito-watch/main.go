package main

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"math/rand"
	stdhttp "net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	fhttp "github.com/bogdanfinn/fhttp"
	tls_client "github.com/bogdanfinn/tls-client"
	"github.com/bogdanfinn/tls-client/profiles"
)

type Ad struct {
	ID          string
	Title       string
	Price       int
	Description string
	URL         string
	Img         string
}

const defaultSearchURL = "https://www.avito.ru/all/telefony/smart-chasy/apple-ASgBAgICA0SwwQ3IxpsDmo4Yqp6cA4KgGLC10xU?d=1&f=ASgBAQECBESwwQ3IxpsDpP4XsrmbA5qOGKqenAOCoBiwtdMVAUD~nxh04LXTFd610xXctdMVyLXTFZSU1BXAtdMVsrXTFQJFxpoMF3siZnJvbSI6MjUwMCwidG8iOjk1MDB9gKAYFXsiZnJvbSI6NDQsInRvIjpudWxsfQ&localPriority=0&s=104"

var (
	minPrice         = envInt("MIN_PRICE", 4000)
	maxSearchPrice   = envInt("MAX_SEARCH_PRICE", 9500)
	checkIntervalMin = envInt("CHECK_INTERVAL_MIN", 120)
	checkIntervalMax = envInt("CHECK_INTERVAL_MAX", 210)
	heartbeatMin     = envInt("HEARTBEAT_MIN", 180)
	searchURL        = envStr("SEARCH_URL", defaultSearchURL)
	tgBotToken       = strings.TrimSpace(os.Getenv("TG_BOT_TOKEN"))
	tgChatID         = strings.TrimSpace(os.Getenv("TG_CHAT_ID"))
	avitoCookie      = strings.TrimSpace(os.Getenv("AVITO_COOKIE"))
	proxyURL         = strings.TrimSpace(os.Getenv("PROXY"))
	seenFile         = envStr("SEEN_FILE", "/tmp/avito_seen_ids.json")

	reAW        = regexp.MustCompile(`apple\s*watch|эпл\s*вотч|эппл\s*вотч|\baw\b`)
	reBadSize   = regexp.MustCompile(`\b(38|40|41|42|49)\s*(?:мм|mm)\b`)
	reS10       = regexp.MustCompile(`(?:series|серия|watch|вотч|s|aw)\s*10\b|\b10\s*(?:серия|series|46)`)
	reS9        = regexp.MustCompile(`(?:series|серия|watch|вотч|s|aw)\s*9\b|\b9\s*(?:серия|series|45)`)
	reS8        = regexp.MustCompile(`(?:series|серия|watch|вотч|s|aw)\s*8\b|\b8\s*(?:серия|series|45)`)
	reS7        = regexp.MustCompile(`(?:series|серия|watch|вотч|s|aw)\s*7\b|\b7\s*(?:серия|series|45)`)
	reSE2       = regexp.MustCompile(`\b(?:se\s*2|se2|se\s*2022|se\s*2023)\b|(?:^|[^а-яa-z0-9])(?:се\s*2|se\s*2\s*поколен)`)
	reNegPrefix = regexp.MustCompile(`(?:^|[^а-яa-z0-9])(?:без|нет|отсутствуют)\s+(?:каких[- ]либо\s+)?(?:ни\s+)?(?:царапин[а-я]*|скол[а-я]*|трещин[а-я]*|дефект[а-я]*|потертост[а-я]*|коц[а-я]*|вмятин[а-я]*|нюанс[а-я]*|проблем[а-я]*)(?:\s*(?:,|и|или|ни)\s+(?:царапин[а-я]*|скол[а-я]*|трещин[а-я]*|дефект[а-я]*|потертост[а-я]*|коц[а-я]*|вмятин[а-я]*|нюанс[а-я]*|проблем[а-я]*))*`)
	reNegSuffix = regexp.MustCompile(`(?:царапин[а-я]*|скол[а-я]*|трещин[а-я]*|потертост[а-я]*|дефект[а-я]*)\s+нет(?:$|[^а-яa-z0-9])`)
	reBadCable  = regexp.MustCompile(`(?:кабель|шнур|зарядк[а-я]*|провод)\s*(?:не\s*ориг|копи[а-я]*|аналог|китай[а-я]*|нет|отсутств)|(?:не\s*ориг[а-я]*|копи[а-я]*|аналог|китайск[а-я]*)\s*(?:кабель|шнур|зарядк[а-я]*|провод)|без\s*(?:зарядк[а-я]*|кабел[а-я]*|шнур[а-я]*|провод[а-я]*)`)
	reBat1      = regexp.MustCompile(`(?:акб|батаре[а-я]*|аккумулятор[а-я]*|емкост[а-я]*)\s*[:\-–—]?\s*(\d{2,3})\s*%?`)
	reBat2      = regexp.MustCompile(`(\d{2,3})\s*%\s*(?:акб|батаре[а-я]*|аккумулятор[а-я]*)`)
)

func envStr(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func logMsg(format string, args ...any) {
	fmt.Printf("[%s] "+format+"\n", append([]any{time.Now().Format("15:04:05")}, args...)...)
}

func normalize(s string) string {
	return strings.ReplaceAll(strings.ToLower(s), "ё", "е")
}

func containsAny(s string, words []string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func detectModel(title, fullText string) string {
	t := normalize(title)
	text := normalize(fullText)

	if !reAW.MatchString(text) || reBadSize.MatchString(t) {
		return ""
	}

	switch {
	case reS10.MatchString(text):
		return "Apple Watch Series 10"
	case reS9.MatchString(text):
		return "Apple Watch Series 9"
	case reS8.MatchString(text):
		return "Apple Watch Series 8"
	case reS7.MatchString(text):
		return "Apple Watch Series 7"
	case reSE2.MatchString(text):
		return "Apple Watch SE 2"
	default:
		return ""
	}
}

func checkCondition(title, desc string) (bool, string) {
	t := normalize(title)
	text := normalize(title + " " + desc)

	titleStop := []string{
		"ремешок", "ремешки", "браслет", "чехол", "бампер", "стекло для",
		"пленка для", "коробка от", "зарядка для", "кабель для", "копия",
		"реплика", "аналог", "люкс", "подделка", "муляж", "макет",
		"на запчасти", "выкуп", "скупка", "ремонт", "обмен",
	}
	if containsAny(t, titleStop) {
		return false, ""
	}

	cleaned := reNegPrefix.ReplaceAllString(text, " ")
	cleaned = reNegSuffix.ReplaceAllString(cleaned, " ")

	defectWords := []string{
		"разбит", "трещин", "скол", "битый", "битое", "битые", "на запчасти",
		"под замену", "донор", "не включа", "не работ", "не заряж", "глючит",
		"полос", "выгоран", "пятн", "отклеи", "вздул", "icloud", "айклауд",
		"заблокир", "залочен", "пароль", "копия", "реплик", "люкс копия",
		"фейк", "подделк", "китайск", "под ремонт", "дефект", "утоплен",
		"после воды", "сломан", "неисправ",
	}
	if containsAny(cleaned, defectWords) {
		return false, ""
	}

	if reBadCable.MatchString(text) {
		return false, ""
	}

	var batStr string
	if m := reBat1.FindStringSubmatch(text); len(m) > 1 {
		batStr = m[1]
	} else if m := reBat2.FindStringSubmatch(text); len(m) > 1 {
		batStr = m[1]
	}

	if batStr != "" {
		pct, err := strconv.Atoi(batStr)
		if err != nil || pct < 80 || pct > 100 {
			return false, ""
		}
		return true, fmt.Sprintf("АКБ: %d%%", pct)
	}

	return true, "АКБ не указана"
}

func newClient() (tls_client.HttpClient, error) {
	jar := tls_client.NewCookieJar()
	opts := []tls_client.HttpClientOption{
		tls_client.WithTimeoutSeconds(25),
		tls_client.WithClientProfile(profiles.Chrome_131),
		tls_client.WithCookieJar(jar),
	}
	if proxyURL != "" {
		opts = append(opts, tls_client.WithProxyUrl(proxyURL))
	}
	client, err := tls_client.NewHttpClient(tls_client.NewNoopLogger(), opts...)
	if err != nil {
		return nil, err
	}

	req, _ := fhttp.NewRequest(fhttp.MethodGet, "https://www.avito.ru/", nil)
	setChromeHeaders(req, "")
	if resp, err := client.Do(req); err == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		logMsg("Прогрев avito.ru: HTTP %d", resp.StatusCode)
	} else {
		logMsg("Ошибка прогрева avito.ru: %v", err)
	}
	time.Sleep(time.Duration(3+rand.Intn(4)) * time.Second)
	return client, nil
}

func setChromeHeaders(req *fhttp.Request, referer string) {
	secFetchSite := "none"
	if referer != "" {
		secFetchSite = "same-origin"
	}

	h := fhttp.Header{
		"accept":                    {"text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8"},
		"accept-language":           {"ru-RU,ru;q=0.9,en-US;q=0.8,en;q=0.7"},
		"sec-ch-ua":                 {`"Google Chrome";v="131", "Chromium";v="131", "Not_A Brand";v="24"`},
		"sec-ch-ua-mobile":          {"?0"},
		"sec-ch-ua-platform":        {`"Windows"`},
		"sec-fetch-dest":            {"document"},
		"sec-fetch-mode":            {"navigate"},
		"sec-fetch-site":            {secFetchSite},
		"sec-fetch-user":            {"?1"},
		"upgrade-insecure-requests": {"1"},
		"user-agent":                {"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"},
		fhttp.HeaderOrderKey: {
			"sec-ch-ua", "sec-ch-ua-mobile", "sec-ch-ua-platform",
			"upgrade-insecure-requests", "user-agent", "accept",
			"sec-fetch-site", "sec-fetch-mode", "sec-fetch-user", "sec-fetch-dest",
			"referer", "accept-language", "cookie",
		},
	}
	if referer != "" {
		h.Set("referer", referer)
	}
	if avitoCookie != "" {
		h.Set("cookie", avitoCookie)
	}
	req.Header = h
}

func parseAds(body string) []Ad {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(body))
	if err != nil {
		return nil
	}
	var out []Ad
	doc.Find(`div[data-marker="item"]`).Each(func(_ int, s *goquery.Selection) {
		id, ok := s.Attr("data-item-id")
		if !ok || id == "" {
			return
		}
		link := s.Find(`a[data-marker="item-title"]`).First()
		href, _ := link.Attr("href")
		if href == "" {
			return
		}
		href = strings.Split(href, "?")[0]
		fullURL := href
		if strings.HasPrefix(href, "/") {
			fullURL = "https://www.avito.ru" + href
		}

		title, _ := link.Attr("title")
		if title == "" {
			title = strings.TrimSpace(link.Text())
		}

		price := 0
		if p, ok := s.Find(`meta[itemprop="price"]`).Attr("content"); ok {
			price, _ = strconv.Atoi(p)
		}

		desc, ok := s.Find(`meta[itemprop="description"]`).Attr("content")
		if !ok {
			desc = strings.Join(strings.Fields(s.Text()), " ")
		}

		img := ""
		imgEl := s.Find(`img[itemprop="image"], img[src*="img.avito.st"]`).First()
		if v, ok := imgEl.Attr("src"); ok && v != "" {
			img = v
		} else if v, ok := imgEl.Attr("data-src"); ok {
			img = v
		}

		out = append(out, Ad{
			ID:          id,
			Title:       title,
			Price:       price,
			Description: desc,
			URL:         fullURL,
			Img:         img,
		})
	})
	return out
}

func sendTelegram(caption, imgURL string, silent bool) {
	if tgBotToken == "" || tgChatID == "" {
		logMsg("[TG] Токен или chat_id не заданы")
		return
	}
	httpClient := &stdhttp.Client{Timeout: 15 * time.Second}
	silentStr := "false"
	if silent {
		silentStr = "true"
	}

	if imgURL != "" {
		form := url.Values{
			"chat_id":              {tgChatID},
			"photo":                {imgURL},
			"caption":              {caption},
			"parse_mode":           {"HTML"},
			"disable_notification": {silentStr},
		}
		if resp, err := httpClient.PostForm("https://api.telegram.org/bot"+tgBotToken+"/sendPhoto", form); err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == 200 {
				return
			}
			logMsg("[TG sendPhoto HTTP %d] пробуем текстом...", resp.StatusCode)
		} else {
			logMsg("[TG sendPhoto ошибка] %v", err)
		}
	}

	form := url.Values{
		"chat_id":                  {tgChatID},
		"text":                     {caption},
		"parse_mode":               {"HTML"},
		"disable_web_page_preview": {"false"},
		"disable_notification":     {silentStr},
	}
	resp, err := httpClient.PostForm("https://api.telegram.org/bot"+tgBotToken+"/sendMessage", form)
	if err != nil {
		logMsg("[TG sendMessage ошибка] %v", err)
		return
	}
	respBody, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 {
		logMsg("[TG sendMessage HTTP %d] %s", resp.StatusCode, string(respBody))
	}
}

func loadSeen() map[string]bool {
	m := make(map[string]bool)
	b, err := os.ReadFile(seenFile)
	if err != nil {
		return m
	}
	var ids []string
	if json.Unmarshal(b, &ids) == nil {
		for _, id := range ids {
			m[id] = true
		}
	}
	return m
}

func saveSeen(m map[string]bool) {
	ids := make([]string, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	if len(ids) > 3000 {
		ids = ids[len(ids)-3000:]
	}
	if b, err := json.Marshal(ids); err == nil {
		_ = os.WriteFile(seenFile, b, 0644)
	}
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

func main() {
	seen := loadSeen()
	logMsg("Старт avito-watch (Chrome 131, %d-%d ₽, интервал %d-%dс, пульс=%dм, cookie=%v, proxy=%v)",
		minPrice, maxSearchPrice, checkIntervalMin, checkIntervalMax, heartbeatMin, avitoCookie != "", proxyURL != "")

	sendTelegram(fmt.Sprintf(
		"🚀 <b>avito-watch запущен</b>\nДиапазон: %d – %d ₽ | РФ / МСК / МО (только доставка)\nИнтервал: %d–%dс | Пульс: раз в %d мин",
		minPrice, maxSearchPrice, checkIntervalMin, checkIntervalMax, heartbeatMin,
	), "", true)

	client, err := newClient()
	if err != nil {
		logMsg("Ошибка инициализации TLS-клиента: %v", err)
		os.Exit(1)
	}

	consecutive429 := 0
	firstOKReported := false
	lastHeartbeat := time.Now()
	hbCycles, hbAds, hb429, hbMatches := 0, 0, 0, 0

	for {
		req, _ := fhttp.NewRequest(fhttp.MethodGet, searchURL, nil)
		setChromeHeaders(req, "https://www.avito.ru/")

		resp, err := client.Do(req)
		if err != nil {
			logMsg("Ошибка сети: %v", err)
			time.Sleep(time.Duration(checkIntervalMin) * time.Second)
			continue
		}

		bodyBytes, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		body := string(bodyBytes)
		lowBody := strings.ToLower(body)

		if resp.StatusCode == 429 || strings.Contains(lowBody, "доступ ограничен") || strings.Contains(lowBody, "qrator") {
			consecutive429++
			hb429++
			backoff := 300 * consecutive429
			if backoff > 1800 {
				backoff = 1800
			}
			backoff += 15 + rand.Intn(45)
			logMsg("Антибот/429 (подряд: %d). Пауза %d сек и пересоздание сессии...", consecutive429, backoff)

			if consecutive429 == 3 {
				sendTelegram(fmt.Sprintf(
					"⚠️ <b>Авито отдаёт 429</b> (%d раза подряд).\nУшёл в паузу на %d мин.",
					consecutive429, backoff/60,
				), "", true)
			}

			time.Sleep(time.Duration(backoff) * time.Second)
			if c, e := newClient(); e == nil {
				client = c
			}
			continue
		}

		if resp.StatusCode != 200 {
			logMsg("Неожиданный HTTP %d", resp.StatusCode)
			time.Sleep(time.Duration(checkIntervalMin) * time.Second)
			continue
		}

		consecutive429 = 0
		ads := parseAds(body)
		if len(ads) == 0 {
			_ = os.WriteFile("/app/data/debug.html", bodyBytes, 0644)
			logMsg("DEBUG: bytes=%d, ct=%s, head=%q",
				len(bodyBytes),
				resp.Header.Get("Content-Type"),
				truncateRunes(strings.Join(strings.Fields(body), " "), 180),
			)
		}

		matches := 0
		for _, ad := range ads {
			if seen[ad.ID] {
				continue
			}
			seen[ad.ID] = true

			model := detectModel(ad.Title, ad.Title+" "+ad.Description)
			if model == "" || ad.Price < minPrice || ad.Price > maxSearchPrice {
				continue
			}

			ok, batInfo := checkCondition(ad.Title, ad.Description)
			if !ok {
				continue
			}

			matches++
			hbMatches++
			caption := fmt.Sprintf(
				"⌚ <b>%s</b>\n📌 %s\n💰 <b>%d ₽</b> | 🔋 %s\n🚚 Только Авито Доставка (РФ / МСК / МО)\n📝 %s...\n🔗 %s",
				model,
				html.EscapeString(ad.Title),
				ad.Price, batInfo,
				html.EscapeString(truncateRunes(ad.Description, 220)),
				ad.URL,
			)
			logMsg("MATCH: %s | %d ₽ | %s", model, ad.Price, ad.URL)
			sendTelegram(caption, ad.Img, false)
		}

		saveSeen(seen)
		hbCycles++
		hbAds += len(ads)
		logMsg("Цикл ОК: карточек=%d, совпадений=%d", len(ads), matches)

		if !firstOKReported {
			firstOKReported = true
			sample := "—"
			if len(ads) > 0 {
				sample = fmt.Sprintf("%s (%d ₽)", html.EscapeString(truncateRunes(ads[0].Title, 60)), ads[0].Price)
			}
			sendTelegram(fmt.Sprintf(
				"✅ <b>Первый проход ОК</b>\nСпарсено карточек: <b>%d</b>\nПодошло под фильтры: <b>%d</b>\nПример свежей карточки: %s",
				len(ads), matches, sample,
			), "", true)
		} else if heartbeatMin > 0 && time.Since(lastHeartbeat) >= time.Duration(heartbeatMin)*time.Minute {
			sendTelegram(fmt.Sprintf(
				"💓 <b>Пульс avito-watch</b> (за %d мин)\nЦиклов ОК: %d | Карточек: %d\n429: %d | Находок: %d",
				heartbeatMin, hbCycles, hbAds, hb429, hbMatches,
			), "", true)
			lastHeartbeat = time.Now()
			hbCycles, hbAds, hb429, hbMatches = 0, 0, 0, 0
		}

		span := checkIntervalMax - checkIntervalMin + 1
		if span < 1 {
			span = 1
		}
		delay := checkIntervalMin + rand.Intn(span)
		time.Sleep(time.Duration(delay) * time.Second)
	}
}