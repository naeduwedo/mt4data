# datadown — Dukascopy 历史数据下载 & MT4 格式转换工具

从 [Dukascopy Bank](https://www.dukascopy.com/swiss/english/marketwatch/historical/) 免费下载高质量历史价格数据（外汇、加密货币、贵金属、指数等），并转换为 MetaTrader 4 策略测试可用的 `.hst` 文件。

---

## 工具概览

| 工具 | 功能 | 输入 | 输出 |
|------|------|------|------|
| `datadown` | 从 Dukascopy 数据源下载历史数据 | 命令行参数（品种、日期、周期） | CSV 文件 |
| `csvtohst` | CSV 转 MT4 HST 二进制格式 | CSV 文件 | `.hst` 文件 |

**完整工作流**：

```
Dukascopy API ──→ datadown ──→ CSV ──→ csvtohst ──→ .hst ──→ MT4 策略测试
```

---

## 环境要求

### 编译

- **Go** 1.21 或更高版本
- 零外部 Go 依赖（仅使用标准库）

### 运行时

| 工具 | 额外依赖 |
|------|---------|
| `datadown` | `xz`（LZMA 解压）。Windows 建议安装 [7-Zip](https://www.7-zip.org/) 或 [xz for Windows](https://tukaani.org/xz/)；Linux/macOS 安装 `xz-utils` |
| `csvtohst` | 无（纯 Go 标准库） |

> 如果系统有 `7z`/`7za`，datadown 会自动使用 7-Zip 进行 LZMA 解压。

---

## 编译

```bash
# 进入项目目录
cd datadown

# 编译两个工具
go build -o datadown.exe ./cmd/datadown/
go build -o csvtohst.exe ./cmd/csvtohst/

# Linux/macOS
go build -o datadown ./cmd/datadown/
go build -o csvtohst ./cmd/csvtohst/
```

---

## 使用方法

### 1. datadown — 下载历史数据

从 Dukascopy 下载指定品种和时间范围的 OHLC（K线）或 Tick 数据，保存为 CSV。

```bash
datadown -s <品种> -start <开始> -end <结束> [-t 周期] [-d 小数位] [-p 价格类型] [-o 输出目录]
```

#### 参数说明

| 参数 | 必填 | 说明 | 示例 |
|------|------|------|------|
| `-s` | 是 | 交易品种代码 | `EURUSD`, `BTCUSD`, `XAUUSD` |
| `-start` | 是 | 起始日期 `YYYY-MM-DD` | `2024-01-01` |
| `-end` | 是 | 结束日期 `YYYY-MM-DD` | `2024-12-31` |
| `-t` | 否 | 时间周期（默认 `d1`） | `tick`, `m1`, `m5`, `m15`, `m30`, `h1`, `h4`, `d1`, `mn1` |
| `-d` | 否 | 价格小数位数（默认自动推断） | `5`（外汇），`2`（加密货币/金属） |
| `-p` | 否 | 价格类型（默认 `BID`） | `BID` 或 `ASK` |
| `-o` | 否 | 输出目录（默认 `history`） | `./data` |

#### 自动推断规则

- **小数位**：JPY 品种 3 位，加密货币/金属 2 位，其他外汇 5 位
- **文件名**：自动生成为 `{SYMBOL}_{START}_{END}.csv`

#### 示例

```bash
# 下载 EURUSD 2024年全年日线数据
datadown -s EURUSD -start 2024-01-01 -end 2024-12-31

# 下载 BTCUSD 1小时数据
datadown -s BTCUSD -start 2024-01-01 -end 2024-06-30 -t h1 -d 2

# 下载黄金日线数据
datadown -s XAUUSD -start 2024-01-01 -end 2024-12-31 -t d1 -d 2

# 下载 USDJPY 15分钟数据（自动推断3位小数）
datadown -s USDJPY -start 2025-03-01 -end 2025-03-31 -t m15

# 下载 tick 数据（文件较大，建议小范围）
datadown -s EURUSD -start 2025-05-01 -end 2025-05-03 -t tick
```

#### 支持的时间周期

| 参数 | 含义 | 源数据粒度 | 说明 |
|------|------|-----------|------|
| `tick` | 每笔报价 | 小时文件 | 数据量大，建议短日期范围 |
| `m1` | 1分钟 | 日文件 | 聚合自分钟数据 |
| `m5` | 5分钟 | 日文件 | 聚合自分钟数据 |
| `m15` | 15分钟 | 日文件 | 聚合自分钟数据 |
| `m30` | 30分钟 | 日文件 | 聚合自分钟数据 |
| `h1` | 1小时 | 月文件 | 源数据即小时 |
| `h4` | 4小时 | 月文件 | 由小时数据聚合 |
| `d1` | 日线 | 年文件 | 源数据即日线（默认） |
| `mn1` | 月线 | 年文件 | 由日线数据聚合 |

#### 输出 CSV 格式

```csv
Time,Open,High,Low,Close,Volume
2024-01-01 00:00:00,1.10350,1.10510,1.09280,1.09600,145230.50
2024-01-02 00:00:00,1.09601,1.09930,1.09250,1.09800,132560.30
...
```

> 文件包含 BOM 头（`EF BB BF`），可在 Excel 中直接打开并正确显示中文。

---

### 2. csvtohst — 转换为 MT4 HST 格式

将 datadown 下载的 CSV 文件转为 MT4 可识别的 `.hst` 二进制历史数据文件。

```bash
csvtohst -i <输入CSV> [-s 品种] [-p 周期] [-d 小数位] [-o 输出目录] [-n 输出文件名]
```

#### 参数说明

| 参数 | 必填 | 说明 | 示例 |
|------|------|------|------|
| `-i` | 是 | 输入 CSV 文件路径 | `history/EURUSD_2024-01-01_2024-12-31.csv` |
| `-s` | 否 | 品种代码（留空从文件名推断） | `EURUSD` |
| `-p` | 否 | 时间周期（留空从文件名/数据推断） | `d1`, `h1`, `m15` |
| `-d` | 否 | 小数位数（0=自动从价格推断） | `5` |
| `-o` | 否 | 输出目录（默认当前目录） | `./mt4_data` |
| `-n` | 否 | 输出文件名（留空自动生成） | `EURUSDd1.hst` |

#### 自动推断规则

| 推断项 | 来源 | 方法 |
|--------|------|------|
| 品种 | 文件名 | 提取第一个下划线前的6字符（如 `EURUSD_2024...csv` → `EURUSD`） |
| 周期 | 文件名 | 查找周期关键字（如 `h1`, `d1`） |
| 周期 | 数据 | 计算相邻K线的时间差，匹配最接近的标准周期 |
| 小数位 | 数据 | 分析 Close 价格的实际小数位数 |

#### 示例

```bash
# 自动推断所有参数（从 datadown 生成的标准文件名）
csvtohst -i history/EURUSD_2024-01-01_2024-12-31.csv

# 手动指定
csvtohst -i data.csv -s XAUUSD -p h1 -d 2 -o ./mt4_history

# 指定输出文件名
csvtohst -i data.csv -s GBPUSD -p d1 -n GBPUSD_daily.hst
```

#### 输出文件

- 文件名格式：`{SYMBOL}{PERIOD}.hst`（如 `EURUSDd1.hst`, `XAUUSDh1.hst`）
- 可直接放入 MT4 的 `history/<服务器名称>/` 目录
- 在 MT4 中打开图表后自动加载历史数据，可用于 EA 回测

---

## 使用 MT4 HST 文件

1. 将生成的 `.hst` 文件复制到 MT4 安装目录的 `history/<服务器名称>/` 下
2. 打开 MT4，在"工具 → 历史数据中心"可查看导入的历史数据
3. 打开对应品种和周期的图表，MT4 会自动加载 HST 文件
4. 在策略测试器中可使用这些历史数据进行回测

> **注意**：MT4 要求 HST 文件的时间为 UTC 时间。datadown 下载的数据和 csvtohst 生成的 HST 均为 UTC 时间。

---

## MT4 HST 文件格式

### 版本 400（MT4 Build 509+）

#### 文件头（148 字节）

| 偏移 | 大小 | 类型 | 内容 |
|------|------|------|------|
| 0 | 4 | int32 | 版本号 = 400 |
| 4 | 64 | char[64] | 版权字符串 |
| 68 | 12 | char[12] | 品种代码（如 `EURUSD`） |
| 80 | 4 | int32 | 时间周期（分钟数） |
| 84 | 4 | int32 | 小数位数 |
| 88 | 4 | int32 | 创建时间（Unix 时间戳） |
| 92 | 4 | int32 | 最后同步时间 |
| 96 | 52 | int32[13] | 保留（全零） |

#### K线记录（每条 44 字节）

| 偏移 | 大小 | 类型 | 内容 |
|------|------|------|------|
| 0 | 4 | uint32 | 开盘时间（Unix 秒时间戳） |
| 4 | 8 | float64 | 开盘价 |
| 12 | 8 | float64 | 最低价（← 注意：在最高价之前） |
| 20 | 8 | float64 | 最高价 |
| 28 | 8 | float64 | 收盘价 |
| 36 | 8 | float64 | Tick 成交量 |

> 所有字段使用 **Little-Endian** 字节序。

#### 时间周期映射

| 周期 | 分钟数 |
|------|--------|
| M1 | 1 |
| M5 | 5 |
| M15 | 15 |
| M30 | 30 |
| H1 | 60 |
| H4 | 240 |
| D1 | 1440 |
| MN1 | 10080 |

---

## 支持的品种

datadown 支持 Dukascopy 数据源提供的所有品种，包括：

- **外汇**：EURUSD, GBPUSD, USDJPY, AUDUSD, USDCAD, USDCHF, NZDUSD 及 50+ 交叉盘
- **加密货币**：BTCUSD, ETHUSD, LTCUSD, XRPUSD, BCHUSD 等 30+ 品种
- **贵金属**：XAUUSD (黄金), XAGUSD (白银), XPTUSD (铂金), XPDUSD (钯金)
- **商品**：BRENTCMDUSD (布伦特原油), LIGHTCMDUSD (WTI原油), GASCMDUSD (天然气) 等
- **指数**：DEUIDXEUR (德国DAX), FRAIDXEUR (法国CAC), GBRIDXGBP (英国FTSE), USAIDXUSD (美国DJIA), JPNIDXJPY (日本日经)
- **美股 ETF**：SPYUSUSD (标普500), QQQUSUSD (纳斯达克100), DIAUSUSD (道琼斯) 等 60+ ETF

> 如果下载不到数据，可能是品种代码大小写或格式有误，建议全大写。

---

## 常见问题

### Q: `datadown` 报 "未找到可用的解压工具"

**A**: 需要安装 LZMA 解压工具。
- **Windows**：下载 [7-Zip](https://www.7-zip.org/) 并将安装目录加入 PATH，或下载 [xz for Windows](https://tukaani.org/xz/)
- **Linux**：`sudo apt install xz-utils`
- **macOS**：`brew install xz`

### Q: 下载 tick 数据很慢或文件很大

**A**: tick 数据包括每笔报价，一个品种一天可能有数十万条记录。建议：
- 使用较小的日期范围（1-7天）
- 优先使用分钟或小时级别数据进行分析

### Q: HST 文件在 MT4 中看不到

**A**: 检查：
1. `.hst` 文件是否放在正确的 `history/<服务器名>/` 目录下
2. 文件名是否符合 `SYMBOLPERIOD.hst` 格式（如 `EURUSD1440.hst` 或 `EURUSDd1.hst` — 注意 MT4 只识别分钟数格式的旧文件名，推荐使用 `-n` 指定数字文件名：`-n EURUSD1440.hst`）
3. 重启 MT4 后重新打开图表

### Q: 价格数据显示不正确

**A**: 使用 `-d` 参数指定正确的小数位数。常见品种的小数位：
- 外汇（不含JPY）：5位
- JPY 相关：3位
- 贵金属/加密货币/商品：2位

### Q: 可以在 MT5 中使用吗？

**A**: MT5 使用不同的历史数据格式（`.hcc`）。本工具仅生成 MT4 格式。MT5 用户可以从 Dukascopy 下载 CSV 后通过 MT5 的导入功能使用。

---

## 技术细节

### 数据源

datadown 从 `https://datafeed.dukascopy.com/datafeed/` 下载 `.bi5` 格式的历史数据文件。这些文件是 LZMA 压缩的二进制数据：

- **Tick 数据** (20字节/条)：`ms_offset`, `ask`, `bid`, `ask_vol`, `bid_vol`（大端序，3个int32 + 2个float32）
- **K线数据** (24字节/条)：`sec_offset`, `open`, `close`, `low`, `high`, `vol`（大端序，5个int32 + 1个float32）

### URL 格式

```
日线：   {ROOT}/{SYMBOL}/{YEAR}/{TYPE}_candles_day_1.bi5
小时线： {ROOT}/{SYMBOL}/{YEAR}/{MONTH}/{TYPE}_candles_hour_1.bi5
分钟线： {ROOT}/{SYMBOL}/{YEAR}/{MONTH}/{DAY}/{TYPE}_candles_min_1.bi5
Tick：  {ROOT}/{SYMBOL}/{YEAR}/{MONTH}/{DAY}/{HOUR}h_ticks.bi5
```

### CSV 时间戳格式

所有时间均为 **UTC**。CSV 输出格式：`2006-01-02 15:04:05`

---

## 许可证

本项目仅供学习和研究使用。下载的数据版权归 Dukascopy Bank SA 所有。
