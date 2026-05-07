package main

import (
	"encoding/binary"
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// =============================================================================
// CLI 参数
// =============================================================================

var (
	inputCSV = flag.String("i", "", "输入CSV文件路径 (datadown输出的CSV格式)")
	symbol   = flag.String("s", "", "品种代码 (如 EURUSD)，留空则从文件名推断")
	period   = flag.String("p", "", "时间周期: m1, m5, m15, m30, h1, h4, d1, mn1 (留空则从文件名或数据推断)")
	digits   = flag.Int("d", 0, "价格小数位数 (0=自动从数据推断)")
	outDir   = flag.String("o", ".", "输出目录 (默认当前目录)")
	outName  = flag.String("n", "", "输出文件名 (留空则自动生成: SYMBOL_PERIOD.hst)")
)

// =============================================================================
// 常量
// =============================================================================

const HST_HEADER_SIZE = 148
const HST_BAR_SIZE = 44

var periodToMinutes = map[string]int32{
	"m1":  1,
	"m5":  5,
	"m15": 15,
	"m30": 30,
	"h1":  60,
	"h4":  240,
	"d1":  1440,
	"mn1": 10080,
}

var minutesToPeriod = map[int32]string{
	1:     "m1",
	5:     "m5",
	15:    "m15",
	30:    "m30",
	60:    "h1",
	240:   "h4",
	1440:  "d1",
	10080: "mn1",
}

// =============================================================================
// 数据结构
// =============================================================================

type Bar struct {
	Timestamp int64
	Open      float64
	High      float64
	Low       float64
	Close     float64
	Volume    float64
}

// =============================================================================
// 主入口
// =============================================================================

func main() {
	flag.Parse()

	if *inputCSV == "" {
		fmt.Fprintf(os.Stderr, "用法: csvtohst -i <输入CSV文件> [-s 品种] [-p 周期] [-d 小数位] [-o 输出目录] [-n 输出文件名]\n\n")
		fmt.Fprintf(os.Stderr, "示例:\n")
		fmt.Fprintf(os.Stderr, "  csvtohst -i history/EURUSD_2024-01-01_2024-12-31.csv\n")
		fmt.Fprintf(os.Stderr, "  csvtohst -i data.csv -s EURUSD -p d1 -d 5 -o ./mt4_history\n")
		fmt.Fprintf(os.Stderr, "  csvtohst -i data.csv -s XAUUSD -p h1 -d 2\n")
		os.Exit(1)
	}

	log.Printf("读取CSV: %s", *inputCSV)
	records, err := readCSV(*inputCSV)
	if err != nil {
		log.Fatalf("读取CSV失败: %v", err)
	}
	log.Printf("读取到 %d 条K线记录", len(records))

	if len(records) == 0 {
		log.Fatal("CSV文件中没有数据记录")
	}

	sym := strings.ToUpper(*symbol)
	if sym == "" {
		sym = inferSymbol(*inputCSV)
	}
	if sym == "" {
		log.Fatal("无法推断品种，请使用 -s 参数指定")
	}

	per := strings.ToLower(*period)
	var periodMinutes int32
	if per != "" {
		var ok bool
		periodMinutes, ok = periodToMinutes[per]
		if !ok {
			log.Fatalf("不支持的周期: %s (支持: m1, m5, m15, m30, h1, h4, d1, mn1)", per)
		}
	} else {
		periodMinutes = inferPeriod(*inputCSV, records)
	}

	perName, ok := minutesToPeriod[periodMinutes]
	if !ok {
		perName = fmt.Sprintf("%dmin", periodMinutes)
	}

	decDigits := *digits
	if decDigits == 0 {
		decDigits = inferDigits(records)
	}

	var outFile string
	if *outName != "" {
		outFile = filepath.Join(*outDir, *outName)
	} else {
		outFile = filepath.Join(*outDir, fmt.Sprintf("%s%s.hst", sym, perName))
	}

	log.Printf("品种: %s  周期: %s (%d分钟)  小数位: %d", sym, perName, periodMinutes, decDigits)
	log.Printf("输出: %s", outFile)

	if err := writeHST(outFile, sym, periodMinutes, int32(decDigits), records); err != nil {
		log.Fatalf("写入HST失败: %v", err)
	}

	log.Printf("HST文件已生成: %s (%d 条K线)", outFile, len(records))
}

// =============================================================================
// CSV 读取
// =============================================================================

func readCSV(path string) ([]Bar, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	reader := csv.NewReader(f)
	reader.LazyQuotes = true
	reader.TrimLeadingSpace = true

	firstLine, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("读取CSV表头失败: %w", err)
	}

	headerStr := strings.Join(firstLine, ",")
	if strings.HasPrefix(headerStr, "\uFEFFTime") ||
		strings.HasPrefix(headerStr, "Time") ||
		strings.HasPrefix(firstLine[0], "Time") {
		// 已跳过表头
	} else {
		f.Seek(0, 0)
		reader = csv.NewReader(f)
		reader.LazyQuotes = true
		reader.TrimLeadingSpace = true
		reader.Read()
	}

	var bars []Bar
	for {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			log.Printf("警告: 跳过无效行: %v", err)
			continue
		}
		bar, err := parseCSVRow(row)
		if err != nil {
			log.Printf("警告: 跳过无法解析的行: %v", err)
			continue
		}
		bars = append(bars, bar)
	}
	return bars, nil
}

func parseCSVRow(row []string) (Bar, error) {
	if len(row) < 6 {
		return Bar{}, fmt.Errorf("列数不足")
	}
	bar := Bar{}
	var err error
	bar.Timestamp, err = parseTime(row[0])
	if err != nil {
		return Bar{}, fmt.Errorf("时间解析失败: %w", err)
	}
	bar.Open, _ = strconv.ParseFloat(strings.TrimSpace(row[1]), 64)
	bar.High, _ = strconv.ParseFloat(strings.TrimSpace(row[2]), 64)
	bar.Low, _ = strconv.ParseFloat(strings.TrimSpace(row[3]), 64)
	bar.Close, _ = strconv.ParseFloat(strings.TrimSpace(row[4]), 64)
	bar.Volume, _ = strconv.ParseFloat(strings.TrimSpace(row[5]), 64)
	return bar, nil
}

func parseTime(s string) (int64, error) {
	s = strings.TrimSpace(s)
	formats := []string{
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02T15:04:05",
		"2006-01-02",
		"2006.01.02 15:04:05",
		"2006.01.02 15:04",
		"2006.01.02",
	}
	for _, layout := range formats {
		t, err := time.Parse(layout, s)
		if err == nil {
			return t.Unix(), nil
		}
	}
	return 0, fmt.Errorf("无法识别的日期格式: %s", s)
}

// =============================================================================
// 推断逻辑
// =============================================================================

func inferSymbol(path string) string {
	base := filepath.Base(path)
	base = strings.TrimSuffix(base, filepath.Ext(base))
	parts := strings.Split(base, "_")
	if len(parts) >= 1 && len(parts[0]) == 6 {
		return strings.ToUpper(parts[0])
	}
	return ""
}

func inferPeriod(path string, bars []Bar) int32 {
	base := filepath.Base(path)
	lower := strings.ToLower(base)
	for p := range periodToMinutes {
		if strings.Contains(lower, p) {
			return periodToMinutes[p]
		}
	}
	if len(bars) >= 2 {
		diff := bars[1].Timestamp - bars[0].Timestamp
		diffMin := diff / 60
		if diffMin > 0 {
			for _, minutes := range periodToMinutes {
				if diffMin == int64(minutes) {
					return minutes
				}
			}
		}
		if diffMin >= 10080 {
			return 10080
		}
		if diffMin >= 1440 {
			return 1440
		}
		if diffMin >= 240 {
			return 240
		}
		if diffMin >= 60 {
			return 60
		}
		if diffMin >= 30 {
			return 30
		}
		if diffMin >= 15 {
			return 15
		}
		if diffMin >= 5 {
			return 5
		}
		return 1
	}
	return 1440
}

func inferDigits(bars []Bar) int {
	for _, b := range bars {
		if b.Close != 0 {
			s := fmt.Sprintf("%.10f", b.Close)
			s = strings.TrimRight(s, "0")
			dotIdx := strings.IndexByte(s, '.')
			if dotIdx >= 0 {
				digits := len(s) - dotIdx - 1
				if digits > 0 && digits <= 8 {
					return digits
				}
			}
			return 5
		}
	}
	return 5
}

// =============================================================================
// HST 写入
// =============================================================================

func writeHST(path, symbol string, period, digits int32, bars []Bar) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	if err := writeHSTHeader(f, symbol, period, digits); err != nil {
		return err
	}

	for _, b := range bars {
		if err := writeHSTBar(f, b); err != nil {
			return err
		}
	}
	return nil
}

// writeHSTHeader MT4 HST 文件头 (148 bytes, version 400)
//
//	int version;          // 4 bytes
//	char copyright[64];   // 64 bytes
//	char symbol[12];      // 12 bytes
//	int period;           // 4 bytes (minutes)
//	int digits;           // 4 bytes (decimal places)
//	int timesign;         // 4 bytes (creation time)
//	int last_sync;        // 4 bytes
//	int unused[13];       // 52 bytes (zeros)
func writeHSTHeader(f *os.File, symbol string, period, digits int32) error {
	buf := make([]byte, HST_HEADER_SIZE)

	// version = 400
	binary.LittleEndian.PutUint32(buf[0:4], 400)

	// copyright
	copyright := "Copyright 2001-2024, MetaQuotes Software Corp."
	copy(buf[4:68], []byte(copyright))

	// symbol
	symBytes := []byte(symbol)
	if len(symBytes) > 11 {
		symBytes = symBytes[:11]
	}
	copy(buf[68:80], symBytes)

	// period
	binary.LittleEndian.PutUint32(buf[80:84], uint32(period))

	// digits
	binary.LittleEndian.PutUint32(buf[84:88], uint32(digits))

	now := uint32(time.Now().Unix())
	binary.LittleEndian.PutUint32(buf[88:92], now)
	binary.LittleEndian.PutUint32(buf[92:96], now)

	_, err := f.Write(buf)
	return err
}

// writeHSTBar MT4 HST K线记录 (44 bytes, version 400)
//
//	uint    ctm;      // 4 bytes  (Unix timestamp)
//	double  open;     // 8 bytes
//	double  low;      // 8 bytes  ← low before high!
//	double  high;     // 8 bytes
//	double  close;    // 8 bytes
//	double  volume;   // 8 bytes
func writeHSTBar(f *os.File, b Bar) error {
	buf := make([]byte, HST_BAR_SIZE)

	binary.LittleEndian.PutUint32(buf[0:4], uint32(b.Timestamp))
	binary.LittleEndian.PutUint64(buf[4:12], math.Float64bits(b.Open))
	binary.LittleEndian.PutUint64(buf[12:20], math.Float64bits(b.Low))
	binary.LittleEndian.PutUint64(buf[20:28], math.Float64bits(b.High))
	binary.LittleEndian.PutUint64(buf[28:36], math.Float64bits(b.Close))
	binary.LittleEndian.PutUint64(buf[36:44], math.Float64bits(b.Volume))

	_, err := f.Write(buf)
	return err
}
