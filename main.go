package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
)

// --- Флаги командной строки ---

var (
	flagK        = flag.Int("k", 0, "column number to sort by (1-based); 0 means whole line")
	flagNumeric  = flag.Bool("n", false, "compare according to numeric value (float)")
	flagReverse  = flag.Bool("r", false, "reverse the result of comparisons")
	flagUnique   = flag.Bool("u", false, "output only the first of an equal run (unique lines)")
	flagMonth    = flag.Bool("M", false, "compare by month name (Jan, Feb, ... Dec)")
	flagTrimTail = flag.Bool("b", false, "ignore trailing blanks on key (spaces/tabs)")
	flagCheck    = flag.Bool("c", false, "check whether input is sorted; if not, report it")
	flagHuman    = flag.Bool("h", false, "compare human numbers (e.g., 2K 1M 3G; base 1024)")
)

// months сокращённые (GNU sort -M ориентируется на англ. аббревиатуры)
var months = map[string]int{
	"JAN": 1, "FEB": 2, "MAR": 3, "APR": 4,
	"MAY": 5, "JUN": 6, "JUL": 7, "AUG": 8,
	"SEP": 9, "OCT": 10, "NOV": 11, "DEC": 12,
}

// record — одна строка + заранее подготовленный ключ,
// чтобы не пересчитывать его в компараторе.
type record struct {
	line     string  // исходная строка без завершающего \n
	keyStr   string  // строковый ключ (поле -k, либо вся строка)
	num      float64 // числовое значение (если -n), если распарсился
	human    float64 // human number (если -h), если распарсился
	monthVal int     // номер месяца (если -M), если распознан (1..12)
	hasNum   bool
	hasHuman bool
	hasMonth bool
}

// extractKey извлекает ключ из строки по флагам -k и -b.
// -k=0 означает: ключ — вся строка.
// -k>=1: ключ — N-й столбец, разделённый \t.
// -b: отрезаем хвостовые пробелы и табы у ключа (trailing blanks).
func extractKey(line string, k int, trimTail bool) string {
	key := line
	if k > 0 {
		cols := strings.Split(line, "\t")
		// Колонки нумеруются с 1. Если колонки не хватает — пустой ключ.
		if k-1 < len(cols) {
			key = cols[k-1]
		} else {
			key = ""
		}
	}
	if trimTail {
		key = strings.TrimRightFunc(key, func(r rune) bool {
			// trailing blanks: пробелы и табы
			return r == ' ' || r == '\t'
		})
	}
	return key
}

// parseHumanNumber парсит строку вида "1.5K", "2M", "3G", "1024", "10KB", "2MiB".
// Мы принимаем суффиксы (регистр не важен):
//
//	K, M, G, T, P, E
//
// Также допускаем постфиксы "B" или "iB" после буквы размера.
// Основание — 1024.
// Если распарсить не удалось — возвращаем (0,false).
func parseHumanNumber(s string) (float64, bool) {
	if s == "" {
		return 0, false
	}
	// Уберём пробелы по краям, чтобы быть дружелюбнее.
	s = strings.TrimSpace(s)
	// Выделяем ведущую числовую часть (с точкой) и остаток-суффикс.
	// Пример: "1.5K", "2M", "3GiB", "10KB", "42".
	// Пройдёмся по строке, собирая допустимые символы числа.
	var i int
	hasDigit := false
	for i < len(s) {
		r := rune(s[i])
		if (r >= '0' && r <= '9') || r == '.' {
			if r >= '0' && r <= '9' {
				hasDigit = true
			}
			i++
			continue
		}
		break
	}
	if !hasDigit {
		return 0, false
	}
	numPart := s[:i]
	sufPart := strings.ToUpper(strings.TrimSpace(s[i:]))

	val, err := strconv.ParseFloat(numPart, 64)
	if err != nil {
		return 0, false
	}
	// Без суффикса — просто число
	if sufPart == "" {
		return val, true
	}

	// Срезаем необязательный завершающий "B" или "IB".
	// "KB" -> "K", "KiB" -> "KI", "MIB" -> "MI", и т.д.
	sufPart = strings.TrimSuffix(sufPart, "B")
	sufPart = strings.TrimSuffix(sufPart, "IB")

	mult := map[string]float64{
		"K":  1024,
		"M":  1024 * 1024,
		"G":  1024 * 1024 * 1024,
		"T":  1024 * 1024 * 1024 * 1024,
		"P":  1024 * 1024 * 1024 * 1024 * 1024,
		"E":  1024 * 1024 * 1024 * 1024 * 1024 * 1024,
		"KI": 1024,
		"MI": 1024 * 1024,
		"GI": 1024 * 1024 * 1024,
		"TI": 1024 * 1024 * 1024 * 1024,
		"PI": 1024 * 1024 * 1024 * 1024 * 1024,
		"EI": 1024 * 1024 * 1024 * 1024 * 1024 * 1024,
	}
	if m, ok := mult[sufPart]; ok {
		return val * m, true
	}
	// Если суффикс неизвестен — считаем, что парсинг human-числа не удался.
	return 0, false
}

// prepareRecord формирует record: извлекает ключ и сразу пытается
// распарсить числовые/месячные/человекочитаемые значения.
func prepareRecord(line string) record {
	key := extractKey(line, *flagK, *flagTrimTail)

	rec := record{
		line:   line,
		keyStr: key,
	}
	// -n: пробуем float
	if *flagNumeric {
		if v, err := strconv.ParseFloat(strings.TrimSpace(key), 64); err == nil {
			rec.num, rec.hasNum = v, true
		}
	}
	// -h: пробуем human number
	if *flagHuman {
		if v, ok := parseHumanNumber(key); ok {
			rec.human, rec.hasHuman = v, true
		}
	}
	// -M: пробуем месяц (первые 3 буквы)
	if *flagMonth {
		if len(key) >= 3 {
			abbr := strings.ToUpper(key[:3])
			if m, ok := months[abbr]; ok {
				rec.monthVal, rec.hasMonth = m, true
			}
		}
	}
	return rec
}

// less возвращает true, если a < b в соответствии с активными флагами.
func less(a, b record) bool {
	// Порядок приоритета компараторов:
	//   -h (если задан) имеет смысл заменить -n, но в этой реализации допускаем их совместное использование:
	//     сначала сравниваем human, затем, если оба отсутствуют, сравниваем numeric, затем month, затем строково.
	// Это поведение прозрачно и предсказуемо: используются те виды сравнения, которые удалось распознать.

	if *flagHuman {
		if a.hasHuman && b.hasHuman && a.human != b.human {
			if *flagReverse {
				return a.human > b.human
			}
			return a.human < b.human
		}
	}

	if *flagNumeric {
		if a.hasNum && b.hasNum && a.num != b.num {
			if *flagReverse {
				return a.num > b.num
			}
			return a.num < b.num
		}
	}

	if *flagMonth {
		if a.hasMonth && b.hasMonth && a.monthVal != b.monthVal {
			if *flagReverse {
				return a.monthVal > b.monthVal
			}
			return a.monthVal < b.monthVal
		}
	}

	// Строковое сравнение (ключи).
	if *flagReverse {
		return a.keyStr > b.keyStr
	}
	return a.keyStr < b.keyStr
}

// equalKeys проверяет эквивалентность для -u (уникальность по полной строке,
// а не только по ключу — ближе к GNU sort -u).
func equalLines(a, b record) bool {
	return a.line == b.line
}

// readAllLines читает все строки из r в память.
// Возвращает срез строк без завершающего '\n'.
// Используем bufio.Reader для устойчивости к длинным строкам (в отличие от Scanner с дефолтным лимитом).
func readAllLines(r io.Reader) ([]string, error) {
	br := bufio.NewReaderSize(r, 1<<20) // 1 MiB буфер — достаточно эффективно
	var lines []string
	for {
		// Читаем до '\n'. last=true, если это конец файла без '\n'.
		s, err := br.ReadString('\n')
		if s != "" {
			// Удаляем ровно один завершающий '\n' (и возможный '\r' перед ним — для CRLF).
			s = strings.TrimRightFunc(s, func(r rune) bool {
				return r == '\n' || r == '\r'
			})
			lines = append(lines, s)
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, err
		}
	}
	return lines, nil
}

// checkSorted потоково проверяет отсортированность входного потока по текущим правилам.
// Ничего не печатает в STDOUT. Если не отсортировано — пишет сообщение в STDERR и возвращает код ошибки.
func checkSorted(r io.Reader) error {
	br := bufio.NewReaderSize(r, 1<<20)

	var prevRec *record
	lineNo := 0

	for {
		s, err := br.ReadString('\n')
		if s != "" {
			s = strings.TrimRightFunc(s, func(r rune) bool { return r == '\n' || r == '\r' })
			lineNo++
			cur := prepareRecord(s)
			if prevRec != nil {
				// Должно быть prev <= cur (или >= при -r)
				if less(cur, *prevRec) {
					// Сообщаем в стиле “data not sorted” (минималистично).
					fmt.Fprintf(os.Stderr, "disorder at line %d: %q\n", lineNo, s)
					return errors.New("not sorted")
				}
			}
			prevRec = &cur
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

func main() {
	flag.Parse()

	// Определяем источник: файл или stdin
	var in io.Reader = os.Stdin
	args := flag.Args()
	if len(args) > 0 {
		f, err := os.Open(args[0])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer f.Close()
		in = f
	}

	// Режим “только проверка” (-c): потоковая проверка без загрузки всего в память.
	if *flagCheck {
		if err := checkSorted(in); err != nil {
			os.Exit(1)
		}
		// Отсортировано — молча выходим с 0.
		return
	}

	// Читаем все строки (для сортировки).
	lines, err := readAllLines(in)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	// Готовим записи с ключами.
	records := make([]record, 0, len(lines))
	for _, ln := range lines {
		records = append(records, prepareRecord(ln))
	}

	// Сортируем.
	sort.SliceStable(records, func(i, j int) bool {
		return less(records[i], records[j])
	})

	// Если нужно уникализовать — фильтруем соседние дубликаты целых строк.
	out := bufio.NewWriterSize(os.Stdout, 1<<20)
	defer out.Flush()

	if *flagUnique && len(records) > 0 {
		prev := records[0]
		fmt.Fprintln(out, prev.line)
		for i := 1; i < len(records); i++ {
			if !equalLines(prev, records[i]) {
				fmt.Fprintln(out, records[i].line)
				prev = records[i]
			}
		}
		return
	}

	// Обычный вывод.
	for _, rec := range records {
		fmt.Fprintln(out, rec.line)
	}
}
