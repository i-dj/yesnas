package files

import (
	"archive/zip"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"io"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"yesnas/internal/steady"
)

const (
	maxPart   = 32 << 20 // maximum size of one part after decompression
	maxImages = 16 << 20 // all images
	maxBlocks = 5000
	maxRows   = 2000
	maxCols   = 60
)

// Block is a piece of a document. It has only text, tables and images; the web page displays it as is and never runs anything in the document.
type Block struct {
	Kind  string     `json:"kind"` // p h li table img page
	Level int        `json:"level,omitempty"`
	Align string     `json:"align,omitempty"`
	Runs  []Run      `json:"runs,omitempty"`
	Rows  [][]string `json:"rows,omitempty"`
	Src   string     `json:"src,omitempty"`
}

type Run struct {
	Text   string `json:"text"`
	Bold   bool   `json:"bold,omitempty"`
	Italic bool   `json:"italic,omitempty"`
	Under  bool   `json:"under,omitempty"`
}

type node struct {
	XMLName xml.Name
	Attrs   []xml.Attr `xml:",any,attr"`
	Text    string     `xml:",chardata"`
	Kids    []node     `xml:",any"`
}

func (n *node) attr(name string) string {
	for _, a := range n.Attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// get finds the first one along the names; returns an empty one if not found.
func (n *node) get(names ...string) *node {
	for _, name := range names {
		i := slices.IndexFunc(n.Kids, func(k node) bool { return k.XMLName.Local == name })
		if i < 0 {
			return &node{}
		}
		n = &n.Kids[i]
	}
	return n
}

func (n *node) has(name string) bool {
	k := n.get(name)
	return k.XMLName.Local != "" && k.attr("val") != "0" && k.attr("val") != "false" && k.attr("val") != "none"
}

// each looks at every level inside for those named name, in turn.
func (n *node) each(name string, f func(*node)) {
	for i := range n.Kids {
		if n.Kids[i].XMLName.Local == name {
			f(&n.Kids[i])
		} else {
			n.Kids[i].each(name, f)
		}
	}
}

func (n *node) all(name string) string {
	var b strings.Builder
	n.each(name, func(t *node) { b.WriteString(t.Text) })
	return b.String()
}

type office struct {
	z      *zip.Reader
	out    []Block
	images int
	more   bool
}

func (o *office) part(name string) ([]byte, error) {
	f, err := o.z.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxPart+1))
	if err == nil && len(b) > maxPart {
		err = errors.New("The document is too large. Download it to view.")
	}
	return b, err
}

func (o *office) xml(name string) (*node, error) {
	b, err := o.part(name)
	if err != nil {
		return &node{}, err
	}
	var n node
	if err := xml.Unmarshal(b, &n); err != nil {
		return &node{}, errors.New("The document is damaged")
	}
	return &n, nil
}

// links are the other parts that a part references: ID → location.
func (o *office) links(name string) map[string]string {
	out := map[string]string{}
	n, _ := o.xml(path.Join(path.Dir(name), "_rels", path.Base(name)+".rels"))
	for i := range n.Kids {
		k := &n.Kids[i]
		if to := k.attr("Target"); k.attr("TargetMode") != "External" {
			if !strings.HasPrefix(to, "/") {
				to = path.Join(path.Dir(name), to)
			}
			out[k.attr("Id")] = strings.TrimPrefix(to, "/")
		}
	}
	return out
}

func (o *office) add(b Block) {
	if len(o.out) >= maxBlocks {
		o.more = true
		return
	}
	o.out = append(o.out, b)
}

func (o *office) image(name string) {
	kind := map[string]string{".png": "png", ".jpg": "jpeg", ".jpeg": "jpeg", ".gif": "gif", ".webp": "webp", ".bmp": "bmp"}[strings.ToLower(path.Ext(name))]
	if kind == "" || o.images > maxImages {
		return
	}
	b, err := o.part(name)
	if err != nil || o.images+len(b) > maxImages {
		return
	}
	o.images += len(b)
	o.add(Block{Kind: "img", Src: "data:image/" + kind + ";base64," + base64.StdEncoding.EncodeToString(b)})
}

// readOffice reads the content of Word, Excel or PowerPoint; more means it is too long and only the front part is included.
func readOffice(file string) (blocks []Block, more bool, err error) {
	f, err := steady.Open(file)
	if err != nil {
		return nil, false, plain(err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, false, plain(err)
	}
	z, err := zip.NewReader(f, st.Size())
	if errors.Is(err, zip.ErrFormat) {
		return nil, false, errors.New("The document is encrypted or damaged")
	}
	if err != nil {
		return nil, false, plain(err)
	}
	o := &office{z: z, out: []Block{}}
	switch strings.ToLower(path.Ext(file)) {
	case ".docx":
		err = o.word()
	case ".xlsx":
		err = o.sheets()
	case ".pptx":
		err = o.slides()
	default:
		err = errors.New("This document type isn't supported")
	}
	return o.out, o.more, plain(err)
}

var headingName = regexp.MustCompile(`(?i)^(heading|\x{6807}\x{9898}) ?([1-9])$`) // style names in documents: English or Chinese Word

func (o *office) word() error {
	const main = "word/document.xml"
	doc, err := o.xml(main)
	if err != nil {
		return err
	}
	levels := map[string]int{}
	styles, _ := o.xml("word/styles.xml")
	styles.each("style", func(s *node) {
		name := s.get("name").attr("val")
		if m := headingName.FindStringSubmatch(name); m != nil {
			levels[s.attr("styleId")], _ = strconv.Atoi(m[2])
		} else if strings.EqualFold(name, "title") {
			levels[s.attr("styleId")] = 1
		}
	})
	o.body(doc.get("body"), levels, o.links(main))
	return nil
}

func (o *office) body(n *node, levels map[string]int, links map[string]string) {
	for i := range n.Kids {
		k := &n.Kids[i]
		switch k.XMLName.Local {
		case "p":
			pr := k.get("pPr")
			b := Block{Kind: "p", Align: map[string]string{"center": "center", "right": "right", "end": "right"}[pr.get("jc").attr("val")]}
			if l := levels[pr.get("pStyle").attr("val")]; l > 0 {
				b.Kind, b.Level = "h", l
			} else if num := pr.get("numPr"); num.XMLName.Local != "" && num.get("numId").attr("val") != "0" {
				b.Kind = "li"
				b.Level, _ = strconv.Atoi(num.get("ilvl").attr("val"))
			}
			var pics []string
			runs(k, &b, &pics)
			if len(b.Runs) > 0 || len(pics) == 0 {
				o.add(b)
			}
			for _, id := range pics {
				o.image(links[id])
			}
		case "tbl":
			o.table(k)
		case "sdt", "sdtContent", "ins", "customXml": // body text in the table of contents, controls and tracked changes
			o.body(k, levels, links)
		}
	}
}

func runs(n *node, b *Block, pics *[]string) {
	for i := range n.Kids {
		k := &n.Kids[i]
		switch k.XMLName.Local {
		case "pPr", "del", "Fallback": // deleted text; the copy of the same graphic for old versions
			continue
		case "r":
			pr := k.get("rPr")
			r := Run{Bold: pr.has("b"), Italic: pr.has("i"), Under: pr.has("u")}
			for j := range k.Kids {
				switch t := &k.Kids[j]; t.XMLName.Local {
				case "t":
					r.Text += t.Text
				case "tab":
					r.Text += "\t"
				case "br", "cr":
					r.Text += "\n"
				default:
					t.each("blip", func(x *node) { *pics = append(*pics, x.attr("embed")) })
				}
			}
			if r.Text != "" {
				b.Runs = append(b.Runs, r)
			}
		default:
			runs(k, b, pics)
		}
	}
}

func (o *office) table(n *node) {
	b := Block{Kind: "table"}
	n.each("tr", func(tr *node) {
		row := []string{}
		tr.each("tc", func(tc *node) {
			var lines []string
			tc.each("p", func(p *node) { lines = append(lines, p.all("t")) })
			row = append(row, strings.Join(lines, "\n"))
		})
		if len(b.Rows) < maxRows {
			b.Rows = append(b.Rows, row)
		} else {
			o.more = true
		}
	})
	o.add(b)
}

func (o *office) slides() error {
	const main = "ppt/presentation.xml"
	doc, err := o.xml(main)
	if err != nil {
		return err
	}
	links, i := o.links(main), 0
	for _, s := range doc.get("sldIdLst").Kids {
		i++
		id := ""
		for _, a := range s.Attrs { // there are two ids; the one wanted is the referenced one
			if a.Name.Local == "id" && a.Name.Space != "" {
				id = a.Value
			}
		}
		slide, err := o.xml(links[id])
		if err != nil {
			continue
		}
		o.add(Block{Kind: "page", Runs: []Run{{Text: strconv.Itoa(i)}}})
		pics := o.links(links[id])
		o.shapes(slide.get("cSld", "spTree"), pics)
	}
	return nil
}

func (o *office) shapes(n *node, links map[string]string) {
	for i := range n.Kids {
		k := &n.Kids[i]
		switch k.XMLName.Local {
		case "sp":
			kind := k.get("nvSpPr", "nvPr", "ph").attr("type")
			k.get("txBody").each("p", func(p *node) {
				b := Block{Kind: "p"}
				if kind == "title" || kind == "ctrTitle" {
					b.Kind, b.Level = "h", 2
				}
				if t := p.all("t"); strings.TrimSpace(t) != "" {
					b.Runs = []Run{{Text: t}}
					o.add(b)
				}
			})
		case "pic":
			o.image(links[k.get("blipFill", "blip").attr("embed")])
		case "graphicFrame":
			k.each("tbl", o.table)
		case "grpSp":
			o.shapes(k, links)
		}
	}
}

// Excel's built-in date formats; for custom ones, check for year, month and day
var (
	dateQuoted = regexp.MustCompile(`"[^"]*"|\[[^\]]*\]|\\.`)
	dateFormat = func(id int, custom map[int]string) bool {
		if f, ok := custom[id]; ok {
			return strings.ContainsAny(dateQuoted.ReplaceAllString(strings.ToLower(f), ""), "ymdh")
		}
		return id >= 14 && id <= 22 || id >= 27 && id <= 36 || id >= 45 && id <= 47 || id >= 50 && id <= 58
	}
)

func (o *office) sheets() error {
	const main = "xl/workbook.xml"
	doc, err := o.xml(main)
	if err != nil {
		return err
	}
	var words []string
	shared, _ := o.xml("xl/sharedStrings.xml")
	for i := range shared.Kids {
		if k := &shared.Kids[i]; k.XMLName.Local == "si" {
			k.Kids = slices.DeleteFunc(k.Kids, func(n node) bool { return n.XMLName.Local == "rPh" }) // phonetic guide
			words = append(words, k.all("t"))
		}
	}
	styles, _ := o.xml("xl/styles.xml")
	custom, dates := map[int]string{}, []bool{}
	styles.get("numFmts").each("numFmt", func(n *node) {
		id, _ := strconv.Atoi(n.attr("numFmtId"))
		custom[id] = n.attr("formatCode")
	})
	styles.get("cellXfs").each("xf", func(n *node) {
		id, _ := strconv.Atoi(n.attr("numFmtId"))
		dates = append(dates, dateFormat(id, custom))
	})
	epoch := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	if doc.get("workbookPr").attr("date1904") == "1" {
		epoch = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	links := o.links(main)
	doc.get("sheets").each("sheet", func(s *node) {
		id := ""
		for _, a := range s.Attrs {
			if a.Name.Local == "id" {
				id = a.Value
			}
		}
		sheet, e := o.xml(links[id])
		if e != nil {
			err = e
			return
		}
		o.add(Block{Kind: "page", Runs: []Run{{Text: s.attr("name")}}})
		b := Block{Kind: "table"}
		sheet.get("sheetData").each("row", func(r *node) {
			if len(b.Rows) >= maxRows {
				o.more = true
				return
			}
			row := []string{}
			r.each("c", func(c *node) {
				col := column(c.attr("r"), len(row))
				if col >= maxCols {
					o.more = true
					return
				}
				for len(row) <= col {
					row = append(row, "")
				}
				v := c.get("v").Text
				switch style, _ := strconv.Atoi(c.attr("s")); c.attr("t") {
				case "s":
					if i, err := strconv.Atoi(v); err == nil && i >= 0 && i < len(words) {
						v = words[i]
					}
				case "inlineStr":
					v = c.get("is").all("t")
				case "b":
					v = map[string]string{"1": "TRUE", "0": "FALSE"}[v]
				case "", "n":
					if f, err := strconv.ParseFloat(v, 64); err == nil {
						if style >= 0 && style < len(dates) && dates[style] && f >= 0 && f < 3e6 {
							v = day(epoch, f)
						} else {
							v = strconv.FormatFloat(f, 'f', -1, 64)
							if len(v) > 16 { // an error like 0.30000000000000004
								v = strconv.FormatFloat(f, 'g', 12, 64)
							}
						}
					}
				}
				row[col] = v
			})
			b.Rows = append(b.Rows, row)
		})
		if len(b.Rows) > 0 {
			o.add(b)
		}
	})
	if len(o.out) > 0 {
		err = nil
	}
	return err
}

func day(epoch time.Time, f float64) string {
	t := epoch.Add(time.Duration(f*86400+0.5) * time.Second)
	switch {
	case f < 1:
		return t.Format("15:04:05")
	case f == float64(int(f)):
		return t.Format("2006-01-02")
	}
	return t.Format("2006-01-02 15:04")
}

// column is which column a position like C12 is in, from 0; if not written, it continues from the previous cell.
func column(ref string, next int) int {
	n := 0
	for _, c := range ref {
		if c < 'A' || c > 'Z' || n > 1<<20 {
			break
		}
		n = n*26 + int(c-'A') + 1
	}
	if n == 0 {
		return next
	}
	return n - 1
}
