package main

import (
	"encoding/binary"
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// =============================================================================
// CLI 参数
// =============================================================================

var (
	symbol    = flag.String("s", "", "交易品种代码，如 EURUSD, BTCUSD, XAUUSD")
	startStr  = flag.String("start", "", "起始日期 (YYYY-MM-DD)")
	endStr    = flag.String("end", "", "结束日期 (YYYY-MM-DD)")
	timeframe = flag.String("t", "d1", "时间周期: tick, m1, m5, m15, m30, h1, h4, d1, mn1")
	decimal   = flag.Int("d", 0, "价格小数位数 (默认自动推断: 外汇5位, JPY3位, 加密货币2位, 金属2位)")
	priceType = flag.String("p", "BID", "价格类型: BID 或 ASK")
	outDir    = flag.String("o", "history", "输出目录")
)

// =============================================================================
// 数据结构和常量
// =============================================================================

type Candle struct {
	Timestamp int64
	Open      float64
	High      float64
	Low       float64
	Close     float64
	Volume    float64
}

type Tick struct {
	Timestamp int64
	Ask       float64
	Bid       float64
	AskVolume float64
	BidVolume float64
}

type TimeframeType string

const (
	TF_Tick TimeframeType = "tick"
	TF_M1   TimeframeType = "m1"
	TF_M5   TimeframeType = "m5"
	TF_M15  TimeframeType = "m15"
	TF_M30  TimeframeType = "m30"
	TF_H1   TimeframeType = "h1"
	TF_H4   TimeframeType = "h4"
	TF_D1   TimeframeType = "d1"
	TF_MN1  TimeframeType = "mn1"
)

type RangeType string

const (
	RangeHour  RangeType = "hour"
	RangeDay   RangeType = "day"
	RangeMonth RangeType = "month"
	RangeYear  RangeType = "year"
)

const URL_ROOT = "https://datafeed.dukascopy.com/datafeed"

func main() {
	flag.Parse()

	if *symbol == "" || *startStr == "" || *endStr == "" {
		fmt.Fprintf(os.Stderr, "用法: datadown -s <品种> -start <开始日期> -end <结束日期> [-t <周期>] [-d <小数位>] [-p <价格类型>] [-o <输出目录>]\n\n")
		fmt.Fprintf(os.Stderr, "示例:\n")
		fmt.Fprintf(os.Stderr, "  datadown -s EURUSD -start 2024-01-01 -end 2024-12-31\n")
		fmt.Fprintf(os.Stderr, "  datadown -s EURUSD -start 2024-01-01 -end 2024-12-31 -t h1\n")
		fmt.Fprintf(os.Stderr, "  datadown -s BTCUSD -start 2024-01-01 -end 2024-06-30 -t tick -d 2\n")
		os.Exit(1)
	}

	startDate, err := time.Parse("2006-01-02", *startStr)
	if err != nil {
		log.Fatalf("无效的开始日期: %v", err)
	}

	endDate, err := time.Parse("2006-01-02", *endStr)
	if err != nil {
		log.Fatalf("无效的结束日期: %v", err)
	}

	if endDate.Before(startDate) {
		log.Fatal("结束日期必须晚于开始日期")
	}

	tf := TimeframeType(strings.ToLower(*timeframe))
	if !isValidTimeframe(tf) {
		log.Fatalf("无效的时间周期: %s (支持: tick, m1, m5, m15, m30, h1, h4, d1, mn1)", *timeframe)
	}

	pt := strings.ToUpper(*priceType)
	if pt != "BID" && pt != "ASK" {
		log.Fatal("价格类型必须是 BID 或 ASK")
	}

	decPlaces := *decimal
	if decPlaces == 0 {
		decPlaces = inferDecimals(*symbol)
	}

	symbolUpper := strings.ToUpper(*symbol)

	log.Printf("品种: %s  周期: %s  价格类型: %s  小数位: %d", symbolUpper, tf, pt, decPlaces)
	log.Printf("日期范围: %s ~ %s", *startStr, *endStr)

	urls := generateURLs(symbolUpper, pt, tf, startDate, endDate)
	log.Printf("需要下载 %d 个数据文件", len(urls))

	if len(urls) == 0 {
		log.Fatal("没有需要下载的数据文件")
	}

	var candles []Candle
	var ticks []Tick

	if tf == TF_Tick {
		ticks, err = downloadAndParseTicks(urls, decPlaces)
	} else {
		sourceRange := getSourceRange(tf)
		candles, err = downloadAndParseCandles(urls, sourceRange, tf, decPlaces)
	}

	if err != nil {
		log.Fatalf("下载/解析失败: %v", err)
	}

	if len(candles) == 0 && len(ticks) == 0 {
		log.Fatal("未获取到任何数据")
	}

	if err := os.MkdirAll(*outDir, 0755); err != nil {
		log.Fatalf("创建输出目录失败: %v", err)
	}

	fileName := fmt.Sprintf("%s_%s_%s.csv", symbolUpper, *startStr, *endStr)
	filePath := filepath.Join(*outDir, fileName)

	if tf == TF_Tick {
		err = writeTickCSV(filePath, ticks)
	} else {
		err = writeCandleCSV(filePath, candles)
	}

	if err != nil {
		log.Fatalf("写入CSV失败: %v", err)
	}

	log.Printf("数据已保存到: %s (%d 条记录)", filePath, len(candles)+len(ticks))
}

func getSourceRange(tf TimeframeType) RangeType {
	switch tf {
	case TF_Tick:
		return RangeHour
	case TF_M1, TF_M5, TF_M15, TF_M30:
		return RangeDay
	case TF_H1, TF_H4:
		return RangeMonth
	case TF_D1, TF_MN1:
		return RangeYear
	}
	return RangeYear
}

func generateURLs(symbol, priceType string, tf TimeframeType, startDate, endDate time.Time) []string {
	sourceRange := getSourceRange(tf)
	now := time.Now().UTC()
	adjustedEnd := endDate
	if adjustedEnd.After(now) {
		adjustedEnd = now
	}
	dateLimit := getDateLimit(startDate, adjustedEnd, tf)

	var urls []string
	dates := generateDateRange(startDate, dateLimit, sourceRange)
	for _, d := range dates {
		urls = append(urls, buildURL(symbol, priceType, d, sourceRange))
	}
	return urls
}

func buildURL(symbol, priceType string, date time.Time, r RangeType) string {
	y := date.UTC().Year()
	m := date.UTC().Month()
	d := date.UTC().Day()
	h := date.UTC().Hour()
	base := fmt.Sprintf("%s/%s/%04d", URL_ROOT, symbol, y)
	switch r {
	case RangeYear:
		return fmt.Sprintf("%s/%s_candles_day_1.bi5", base, priceType)
	case RangeMonth:
		return fmt.Sprintf("%s/%02d/%s_candles_hour_1.bi5", base, int(m), priceType)
	case RangeDay:
		return fmt.Sprintf("%s/%02d/%02d/%s_candles_min_1.bi5", base, int(m), d, priceType)
	case RangeHour:
		return fmt.Sprintf("%s/%02d/%02d/%02dh_ticks.bi5", base, int(m), d, h)
	}
	return ""
}

func generateDateRange(start, end time.Time, r RangeType) []time.Time {
	var dates []time.Time
	current := startOfRange(start, r)
	endLimit := startOfRange(end, r)
	for !current.After(endLimit) {
		dates = append(dates, current)
		current = advanceRange(current, r)
	}
	return dates
}

func startOfRange(t time.Time, r RangeType) time.Time {
	utc := t.UTC()
	switch r {
	case RangeHour:
		return time.Date(utc.Year(), utc.Month(), utc.Day(), utc.Hour(), 0, 0, 0, time.UTC)
	case RangeDay:
		return time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
	case RangeMonth:
		return time.Date(utc.Year(), utc.Month(), 1, 0, 0, 0, 0, time.UTC)
	case RangeYear:
		return time.Date(utc.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
	}
	return utc
}

func advanceRange(t time.Time, r RangeType) time.Time {
	switch r {
	case RangeHour:
		return t.Add(1 * time.Hour)
	case RangeDay:
		return t.AddDate(0, 0, 1)
	case RangeMonth:
		return t.AddDate(0, 1, 0)
	case RangeYear:
		return t.AddDate(1, 0, 0)
	}
	return t
}

func getDateLimit(start, end time.Time, tf TimeframeType) time.Time {
	now := time.Now().UTC()
	adjusted := end
	if adjusted.After(now) {
		adjusted = now
	}
	if tf == TF_Tick || tf == TF_M1 || tf == TF_M5 || tf == TF_M15 || tf == TF_M30 {
		if end.Sub(start) > time.Hour {
			adjusted = startOfRange(adjusted, RangeHour)
		} else {
			adjusted = advanceRange(startOfRange(adjusted, RangeHour), RangeHour)
		}
	} else if tf == TF_H1 || tf == TF_H4 {
		adjusted = startOfRange(adjusted, RangeMonth)
	} else if tf == TF_D1 || tf == TF_MN1 {
		adjusted = startOfRange(adjusted, RangeYear)
	}
	return adjusted
}

func downloadFile(url string) ([]byte, error) {
	const maxRetries = 3
	var lastErr error
	for i := 0; i < maxRetries; i++ {
		if i > 0 {
			time.Sleep(time.Duration(i) * time.Second)
			log.Printf("重试 %d/%d: %s", i+1, maxRetries, url)
		}
		resp, err := http.Get(url)
		if err != nil {
			lastErr = err
			continue
		}
		defer resp.Body.Close()
		if resp.StatusCode == 404 {
			return nil, nil
		}
		if resp.StatusCode != 200 {
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			lastErr = err
			continue
		}
		if len(data) == 0 {
			return nil, nil
		}
		return data, nil
	}
	return nil, fmt.Errorf("下载失败: %w", lastErr)
}

func decompressLZMA(data []byte) ([]byte, error) {
	for _, cmdName := range []string{"xz", "lzma", "7z", "7za"} {
		decompressed, err := decompressWithCmd(cmdName, data)
		if err == nil {
			return decompressed, nil
		}
	}
	return nil, fmt.Errorf("未找到可用的解压工具 (xz/lzma/7z)，请安装 xz-utils")
}

func decompressWithCmd(cmdName string, data []byte) ([]byte, error) {
	cmdPath, err := exec.LookPath(cmdName)
	if err != nil {
		return nil, err
	}
	var cmd *exec.Cmd
	switch cmdName {
	case "xz":
		cmd = exec.Command(cmdPath, "-d", "--format=lzma", "--stdout")
	case "lzma":
		cmd = exec.Command(cmdPath, "-d", "--stdout")
	case "7z", "7za":
		cmd = exec.Command(cmdPath, "x", "-so", "-tlzma", "-y", "-si")
	default:
		return nil, fmt.Errorf("不支持: %s", cmdName)
	}
	cmd.Stdin = strings.NewReader(string(data))
	cmd.Stderr = os.Stderr
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s 解压失败: %w", cmdName, err)
	}
	return output, nil
}

func parseTickBuffer(data []byte, hourStart time.Time, decimalFactor float64) ([]Tick, error) {
	const recordSize = 20
	if len(data)%recordSize != 0 {
		return nil, fmt.Errorf("tick数据长度异常: %d", len(data))
	}
	hourStartMs := hourStart.UnixMilli()
	ticks := make([]Tick, len(data)/recordSize)
	for i := 0; i < len(data); i += recordSize {
		idx := i / recordSize
		msOffset := int64(binary.BigEndian.Uint32(data[i : i+4]))
		askRaw := int32(binary.BigEndian.Uint32(data[i+4 : i+8]))
		bidRaw := int32(binary.BigEndian.Uint32(data[i+8 : i+12]))
		askVol := float64(math.Float32frombits(binary.BigEndian.Uint32(data[i+12 : i+16])))
		bidVol := float64(math.Float32frombits(binary.BigEndian.Uint32(data[i+16 : i+20])))
		ticks[idx] = Tick{
			Timestamp: hourStartMs + msOffset,
			Ask:       float64(askRaw) / decimalFactor,
			Bid:       float64(bidRaw) / decimalFactor,
			AskVolume: askVol,
			BidVolume: bidVol,
		}
	}
	return ticks, nil
}

func parseCandleBuffer(data []byte, rangeStart time.Time, rangeType RangeType, decimalFactor float64) ([]Candle, error) {
	const recordSize = 24
	if len(data)%recordSize != 0 {
		return nil, fmt.Errorf("K线数据长度异常: %d", len(data))
	}
	rangeStartMs := rangeStart.UnixMilli()
	candles := make([]Candle, len(data)/recordSize)
	for i := 0; i < len(data); i += recordSize {
		idx := i / recordSize
		secOffset := int64(binary.BigEndian.Uint32(data[i : i+4]))
		openRaw := int32(binary.BigEndian.Uint32(data[i+4 : i+8]))
		closeRaw := int32(binary.BigEndian.Uint32(data[i+8 : i+12]))
		lowRaw := int32(binary.BigEndian.Uint32(data[i+12 : i+16]))
		highRaw := int32(binary.BigEndian.Uint32(data[i+16 : i+20]))
		vol := math.Float32frombits(binary.BigEndian.Uint32(data[i+20 : i+24]))
		candles[idx] = Candle{
			Timestamp: rangeStartMs + secOffset*1000,
			Open:      float64(openRaw) / decimalFactor,
			High:      float64(highRaw) / decimalFactor,
			Low:       float64(lowRaw) / decimalFactor,
			Close:     float64(closeRaw) / decimalFactor,
			Volume:    float64(vol),
		}
	}
	return candles, nil
}

func downloadAndParseTicks(urls []string, decimalPlaces int) ([]Tick, error) {
	decimalFactor := math.Pow10(decimalPlaces)
	var allTicks []Tick
	for i, url := range urls {
		log.Printf("[%d/%d] 下载: %s", i+1, len(urls), url)
		data, err := downloadFile(url)
		if err != nil {
			return nil, fmt.Errorf("下载失败: %w", err)
		}
		if len(data) == 0 {
			continue
		}
		decompressed, err := decompressLZMA(data)
		if err != nil {
			return nil, fmt.Errorf("解压失败: %w", err)
		}
		hourStart := extractDateFromURL(url, RangeHour)
		ticks, err := parseTickBuffer(decompressed, hourStart, decimalFactor)
		if err != nil {
			return nil, fmt.Errorf("解析失败: %w", err)
		}
		allTicks = append(allTicks, ticks...)
	}
	sort.Slice(allTicks, func(i, j int) bool {
		return allTicks[i].Timestamp < allTicks[j].Timestamp
	})
	return allTicks, nil
}

func downloadAndParseCandles(urls []string, sourceRange RangeType, targetTF TimeframeType, decimalPlaces int) ([]Candle, error) {
	decimalFactor := math.Pow10(decimalPlaces)
	var allCandles []Candle
	for i, url := range urls {
		log.Printf("[%d/%d] 下载: %s", i+1, len(urls), url)
		data, err := downloadFile(url)
		if err != nil {
			return nil, fmt.Errorf("下载失败: %w", err)
		}
		if len(data) == 0 {
			continue
		}
		decompressed, err := decompressLZMA(data)
		if err != nil {
			return nil, fmt.Errorf("解压失败: %w", err)
		}
		rangeStart := extractDateFromURL(url, sourceRange)
		candles, err := parseCandleBuffer(decompressed, rangeStart, sourceRange, decimalFactor)
		if err != nil {
			return nil, fmt.Errorf("解析失败: %w", err)
		}
		allCandles = append(allCandles, candles...)
		if i < len(urls)-1 && i%5 == 4 {
			time.Sleep(200 * time.Millisecond)
		}
	}
	sort.Slice(allCandles, func(i, j int) bool {
		return allCandles[i].Timestamp < allCandles[j].Timestamp
	})
	allCandles = deduplicateCandles(allCandles)
	sourceTF := getSourceTimeframeAsTF(sourceRange)
	if sourceTF != targetTF {
		log.Printf("正在聚合 %s → %s ...", sourceTF, targetTF)
		allCandles = aggregateCandles(allCandles, sourceTF, targetTF)
	}
	return allCandles, nil
}

func getSourceTimeframeAsTF(r RangeType) TimeframeType {
	switch r {
	case RangeHour:
		return TF_Tick
	case RangeDay:
		return TF_M1
	case RangeMonth:
		return TF_H1
	case RangeYear:
		return TF_D1
	}
	return TF_D1
}

func extractDateFromURL(url string, r RangeType) time.Time {
	re := regexp.MustCompile(`/(\d{4})(?:/(\d{2}))?(?:/(\d{2}))?(?:/(\d{2})h)?`)
	matches := re.FindStringSubmatch(url)
	if len(matches) < 2 {
		return time.Time{}
	}
	year, _ := strconv.Atoi(matches[1])
	month := 1
	day := 1
	hour := 0
	if len(matches) > 2 && matches[2] != "" {
		month, _ = strconv.Atoi(matches[2])
	}
	if len(matches) > 3 && matches[3] != "" {
		day, _ = strconv.Atoi(matches[3])
	}
	if len(matches) > 4 && matches[4] != "" {
		hour, _ = strconv.Atoi(matches[4])
	}
	return time.Date(year, time.Month(month), day, hour, 0, 0, 0, time.UTC)
}

func aggregateCandles(candles []Candle, sourceTF, targetTF TimeframeType) []Candle {
	if len(candles) == 0 {
		return nil
	}
	targetInterval := getCandleInterval(targetTF)
	sourceInterval := getCandleInterval(sourceTF)
	if targetInterval <= sourceInterval {
		return candles
	}
	if targetTF == TF_MN1 {
		return aggregateToMonthly(candles)
	}
	var result []Candle
	var bucket *Candle
	var bucketStart int64
	for _, c := range candles {
		slotStart := (c.Timestamp / targetInterval) * targetInterval
		if bucket == nil || slotStart != bucketStart {
			if bucket != nil {
				result = append(result, *bucket)
			}
			bucket = &Candle{Timestamp: slotStart, Open: c.Open, High: c.High, Low: c.Low, Close: c.Close, Volume: c.Volume}
			bucketStart = slotStart
		} else {
			if c.High > bucket.High {
				bucket.High = c.High
			}
			if c.Low < bucket.Low {
				bucket.Low = c.Low
			}
			bucket.Close = c.Close
			bucket.Volume += c.Volume
		}
	}
	if bucket != nil {
		result = append(result, *bucket)
	}
	return result
}

func aggregateToMonthly(candles []Candle) []Candle {
	var result []Candle
	var bucket *Candle
	var bucketMonth, bucketYear int
	for _, c := range candles {
		t := time.UnixMilli(c.Timestamp).UTC()
		ym, mm := t.Year(), int(t.Month())
		if bucket == nil || ym != bucketYear || mm != bucketMonth {
			if bucket != nil {
				result = append(result, *bucket)
			}
			bucket = &Candle{
				Timestamp: time.Date(ym, time.Month(mm), 1, 0, 0, 0, 0, time.UTC).UnixMilli(),
				Open: c.Open, High: c.High, Low: c.Low, Close: c.Close, Volume: c.Volume,
			}
			bucketYear, bucketMonth = ym, mm
		} else {
			if c.High > bucket.High {
				bucket.High = c.High
			}
			if c.Low < bucket.Low {
				bucket.Low = c.Low
			}
			bucket.Close = c.Close
			bucket.Volume += c.Volume
		}
	}
	if bucket != nil {
		result = append(result, *bucket)
	}
	return result
}

func deduplicateCandles(candles []Candle) []Candle {
	seen := make(map[int64]bool)
	var result []Candle
	for _, c := range candles {
		if !seen[c.Timestamp] {
			seen[c.Timestamp] = true
			result = append(result, c)
		}
	}
	return result
}

func getCandleInterval(tf TimeframeType) int64 {
	switch tf {
	case TF_M1:
		return 60000
	case TF_M5:
		return 300000
	case TF_M15:
		return 900000
	case TF_M30:
		return 1800000
	case TF_H1:
		return 3600000
	case TF_H4:
		return 14400000
	case TF_D1:
		return 86400000
	case TF_MN1:
		return 2592000000
	}
	return 0
}

func writeCandleCSV(filePath string, candles []Candle) error {
	file, err := os.Create(filePath)
	if err != nil {
		return err
	}
	defer file.Close()
	file.Write([]byte{0xEF, 0xBB, 0xBF})
	writer := csv.NewWriter(file)
	defer writer.Flush()
	writer.Write([]string{"Time", "Open", "High", "Low", "Close", "Volume"})
	for _, c := range candles {
		row := []string{
			time.UnixMilli(c.Timestamp).UTC().Format("2006-01-02 15:04:05"),
			fmt.Sprintf("%.5f", c.Open),
			fmt.Sprintf("%.5f", c.High),
			fmt.Sprintf("%.5f", c.Low),
			fmt.Sprintf("%.5f", c.Close),
			fmt.Sprintf("%.2f", c.Volume),
		}
		writer.Write(row)
	}
	return nil
}

func writeTickCSV(filePath string, ticks []Tick) error {
	file, err := os.Create(filePath)
	if err != nil {
		return err
	}
	defer file.Close()
	file.Write([]byte{0xEF, 0xBB, 0xBF})
	writer := csv.NewWriter(file)
	defer writer.Flush()
	writer.Write([]string{"Time", "Ask", "Bid", "AskVolume", "BidVolume"})
	for _, t := range ticks {
		row := []string{
			time.UnixMilli(t.Timestamp).UTC().Format("2006-01-02 15:04:05.000"),
			fmt.Sprintf("%.5f", t.Ask),
			fmt.Sprintf("%.5f", t.Bid),
			fmt.Sprintf("%.2f", t.AskVolume),
			fmt.Sprintf("%.2f", t.BidVolume),
		}
		writer.Write(row)
	}
	return nil
}

func isValidTimeframe(tf TimeframeType) bool {
	switch tf {
	case TF_Tick, TF_M1, TF_M5, TF_M15, TF_M30, TF_H1, TF_H4, TF_D1, TF_MN1:
		return true
	}
	return false
}

func inferDecimals(symbol string) int {
	s := strings.ToUpper(symbol)
	if strings.Contains(s, "JPY") {
		return 3
	}
	for _, c := range []string{"BTC", "ETH", "XRP", "LTC", "BCH", "ADA", "DSH", "EOS", "TRX", "XLM", "UNI", "LNK", "MAT", "MKR", "CMP", "ENJ", "BAT", "YFI"} {
		if strings.HasPrefix(s, c) || strings.HasSuffix(s, c) {
			return 2
		}
	}
	for _, m := range []string{"XAU", "XAG", "XPT", "XPD"} {
		if strings.Contains(s, m) {
			return 2
		}
	}
	return 5
}
