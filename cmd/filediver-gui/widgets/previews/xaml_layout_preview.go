package previews

import (
	"encoding/xml"
	"fmt"
	"image/color"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
)

// xamlLayoutNode is a small, tolerant view of the visual parts of a XAML file.
// It intentionally keeps the original attributes rather than trying to
// emulate Noesis or WPF's full property system.
type xamlLayoutNode struct {
	Tag      string
	Attrs    map[string]string
	Text     string
	Children []*xamlLayoutNode
}

type xamlLayoutDocument struct {
	Root       *xamlLayoutNode
	VisualRoot *xamlLayoutNode
	Width      float64
	Height     float64
	Elements   []xamlLayoutElement
}

type xamlLayoutElement struct {
	Node       *xamlLayoutNode
	X, Y, W, H float64
	Depth      int
}

func parseXamlLayoutDocument(data []byte) (*xamlLayoutDocument, error) {
	d := xml.NewDecoder(strings.NewReader(string(data)))
	var root *xamlLayoutNode
	stack := make([]*xamlLayoutNode, 0, 32)
	for {
		tok, err := d.Token()
		if err != nil {
			if err == io.EOF {
				break
			}
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &xamlLayoutNode{Tag: t.Name.Local, Attrs: make(map[string]string, len(t.Attr))}
			for _, attr := range t.Attr {
				n.Attrs[attr.Name.Local] = attr.Value
			}
			if len(stack) == 0 {
				if root == nil {
					root = n
				} else {
					return nil, fmt.Errorf("XAML has multiple root elements")
				}
			} else {
				parent := stack[len(stack)-1]
				parent.Children = append(parent.Children, n)
			}
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if len(stack) > 0 {
				text := strings.TrimSpace(string(t))
				if text != "" {
					n := stack[len(stack)-1]
					if n.Text != "" {
						n.Text += " "
					}
					n.Text += text
				}
			}
		}
	}
	if root == nil {
		return nil, fmt.Errorf("XAML contains no visual root")
	}

	visualRoot := root
	if strings.EqualFold(root.Tag, "ResourceDictionary") {
		visualRoot = firstVisualDescendant(root)
	}
	if visualRoot == nil {
		return nil, fmt.Errorf("XAML contains no previewable visual elements")
	}

	defaultW, defaultH := 1280.0, 720.0
	if visualRoot.Tag == "DataTemplate" {
		defaultW, defaultH = 480, 280
	}
	w := firstPositiveNumber(root.attr("DesignWidth", "Width"), defaultW)
	h := firstPositiveNumber(root.attr("DesignHeight", "Height"), defaultH)
	if w <= 0 || h <= 0 {
		w, h = 1280, 720
	}
	doc := &xamlLayoutDocument{Root: root, VisualRoot: visualRoot, Width: w, Height: h}
	doc.arrange(visualRoot, 0, 0, w, h, 0)
	return doc, nil
}

func (n *xamlLayoutNode) attr(names ...string) string {
	if n == nil {
		return ""
	}
	for _, name := range names {
		if value, ok := n.Attrs[name]; ok {
			return value
		}
	}
	return ""
}

func firstVisualDescendant(n *xamlLayoutNode) *xamlLayoutNode {
	for _, child := range n.Children {
		if isNonVisualXamlProperty(child.Tag) {
			continue
		}
		if strings.Contains(child.Tag, ".") {
			if found := firstVisualDescendant(child); found != nil {
				return found
			}
			continue
		}
		if child.Tag == "DataTemplate" {
			return child
		}
		if isVisualXamlTag(child.Tag) {
			return child
		}
		if found := firstVisualDescendant(child); found != nil {
			return found
		}
	}
	return nil
}

func isVisualXamlTag(tag string) bool {
	if tag == "" || strings.Contains(tag, ".") {
		return false
	}
	switch tag {
	case "ResourceDictionary", "Style", "Setter", "DataTrigger", "Trigger", "RowDefinition", "ColumnDefinition", "Binding", "Storyboard", "EventTrigger":
		return false
	default:
		return true
	}
}

func isNonVisualXamlProperty(tag string) bool {
	if !strings.Contains(tag, ".") {
		return false
	}
	property := tag[strings.LastIndex(tag, ".")+1:]
	switch property {
	case "Resources", "RowDefinitions", "ColumnDefinitions", "Triggers", "InputBindings", "MergedDictionaries", "VisualStateManager.VisualStateGroups":
		return true
	default:
		return false
	}
}

func (n *xamlLayoutNode) visualChildren() []*xamlLayoutNode {
	var out []*xamlLayoutNode
	var collect func(*xamlLayoutNode)
	collect = func(parent *xamlLayoutNode) {
		for _, child := range parent.Children {
			if isNonVisualXamlProperty(child.Tag) || child.Tag == "ResourceDictionary" || child.Tag == "Style" || child.Tag == "DataTemplate" {
				continue
			}
			if strings.Contains(child.Tag, ".") {
				collect(child)
				continue
			}
			if isVisualXamlTag(child.Tag) {
				out = append(out, child)
			}
		}
	}
	if n != nil {
		collect(n)
	}
	return out
}

func (d *xamlLayoutDocument) arrange(n *xamlLayoutNode, x, y, w, h float64, depth int) {
	if n == nil || strings.EqualFold(n.attr("Visibility"), "Collapsed") || strings.EqualFold(n.attr("Visibility"), "Hidden") {
		return
	}
	margin := parseXamlThickness(n.attr("Margin"))
	x += margin[0]
	y += margin[1]
	w = math.Max(0, w-margin[0]-margin[2])
	h = math.Max(0, h-margin[1]-margin[3])
	measuredW, measuredH := measureXamlNode(n, w, h)
	if explicit := parseXamlNumber(n.attr("Width")); explicit > 0 {
		w = math.Min(w, explicit)
	} else if measuredW > 0 && !isPanelXamlTag(n.Tag) {
		w = math.Min(w, measuredW)
	}
	if explicit := parseXamlNumber(n.attr("Height")); explicit > 0 {
		h = math.Min(h, explicit)
	} else if measuredH > 0 && !isPanelXamlTag(n.Tag) {
		h = math.Min(h, measuredH)
	}
	x, y = alignXamlRect(n, x, y, w, h, measuredW, measuredH)
	d.Elements = append(d.Elements, xamlLayoutElement{Node: n, X: x, Y: y, W: w, H: h, Depth: depth})

	children := n.visualChildren()
	if len(children) == 0 {
		return
	}
	switch n.Tag {
	case "StackPanel":
		d.arrangeStack(children, n.attr("Orientation"), x, y, w, h, depth+1)
	case "Canvas":
		for _, child := range children {
			cx := x + parseXamlNumber(child.attr("Canvas.Left"))
			cy := y + parseXamlNumber(child.attr("Canvas.Top"))
			cw, ch := measureXamlNode(child, w, h)
			if cw == 0 {
				cw = w
			}
			if ch == 0 {
				ch = h
			}
			d.arrange(child, cx, cy, cw, ch, depth+1)
		}
	case "Grid":
		d.arrangeGrid(n, children, x, y, w, h, depth+1)
	default:
		for _, child := range children {
			d.arrange(child, x, y, w, h, depth+1)
		}
	}
}

func (d *xamlLayoutDocument) arrangeStack(children []*xamlLayoutNode, orientation string, x, y, w, h float64, depth int) {
	vertical := !strings.EqualFold(orientation, "Horizontal")
	cursor := y
	if !vertical {
		cursor = x
	}
	for _, child := range children {
		cw, ch := measureXamlNode(child, w, h)
		if vertical {
			if ch == 0 {
				ch = math.Max(30, h/float64(len(children)))
			}
			if cw == 0 {
				cw = w
			}
			d.arrange(child, x, cursor, cw, math.Min(ch, y+h-cursor), depth)
			cursor += ch + parseXamlThickness(child.attr("Margin"))[1] + parseXamlThickness(child.attr("Margin"))[3]
		} else {
			if cw == 0 {
				cw = math.Max(80, w/float64(len(children)))
			}
			if ch == 0 {
				ch = h
			}
			d.arrange(child, cursor, y, math.Min(cw, x+w-cursor), ch, depth)
			cursor += cw + parseXamlThickness(child.attr("Margin"))[0] + parseXamlThickness(child.attr("Margin"))[2]
		}
	}
}

func (d *xamlLayoutDocument) arrangeGrid(grid *xamlLayoutNode, children []*xamlLayoutNode, x, y, w, h float64, depth int) {
	rows, cols := gridDefinitionCount(grid, "RowDefinitions"), gridDefinitionCount(grid, "ColumnDefinitions")
	maxRow, maxCol := 0, 0
	for _, child := range children {
		maxRow = max(maxRow, parseXamlInt(child.attr("Grid.Row", "Row")))
		maxCol = max(maxCol, parseXamlInt(child.attr("Grid.Column", "Column")))
	}
	rows = max(rows, maxRow+1)
	cols = max(cols, maxCol+1)
	rows, cols = max(rows, 1), max(cols, 1)
	cellW, cellH := w/float64(cols), h/float64(rows)
	for _, child := range children {
		row := min(max(0, parseXamlInt(child.attr("Grid.Row", "Row"))), rows-1)
		col := min(max(0, parseXamlInt(child.attr("Grid.Column", "Column"))), cols-1)
		rowSpan := max(1, parseXamlInt(child.attr("Grid.RowSpan", "RowSpan")))
		colSpan := max(1, parseXamlInt(child.attr("Grid.ColumnSpan", "ColumnSpan")))
		cellX, cellY := x+float64(col)*cellW, y+float64(row)*cellH
		spanW := math.Min(w-float64(col)*cellW, cellW*float64(colSpan))
		spanH := math.Min(h-float64(row)*cellH, cellH*float64(rowSpan))
		d.arrange(child, cellX, cellY, spanW, spanH, depth)
	}
}

func gridDefinitionCount(n *xamlLayoutNode, suffix string) int {
	for _, child := range n.Children {
		if strings.HasSuffix(child.Tag, "."+suffix) {
			return max(1, len(child.Children))
		}
	}
	return 0
}

func measureXamlNode(n *xamlLayoutNode, availW, availH float64) (float64, float64) {
	w, h := parseXamlNumber(n.attr("Width")), parseXamlNumber(n.attr("Height"))
	text := xamlNodeText(n)
	fontSize := firstPositiveNumber(n.attr("FontSize"), 18)
	switch n.Tag {
	case "TextBlock", "Label", "Run":
		if w == 0 {
			w = math.Min(availW, math.Max(24, float64(len([]rune(text)))*fontSize*0.54+4))
		}
		if h == 0 {
			h = fontSize * 1.55
		}
	case "Image":
		if h == 0 {
			h = math.Min(72, availH)
		}
	case "Button", "ToggleButton", "CheckBox", "RadioButton", "ComboBox":
		if w == 0 {
			w = math.Min(availW, math.Max(100, float64(len([]rune(text)))*fontSize*0.58+28))
		}
		if h == 0 {
			h = 36
		}
	case "Rectangle", "Path":
		if w == 0 {
			w = 64
		}
		if h == 0 {
			h = 64
		}
	default:
		if !isPanelXamlTag(n.Tag) {
			if w == 0 {
				w = math.Min(120, availW)
			}
			if h == 0 {
				h = 32
			}
		}
	}
	return w, h
}

func isPanelXamlTag(tag string) bool {
	switch tag {
	case "Grid", "Canvas", "StackPanel", "DockPanel", "WrapPanel", "Border", "Viewbox", "ScrollViewer", "ContentControl", "ContentPresenter", "Component", "UserControl", "ControlTemplate", "DataTemplate":
		return true
	default:
		return false
	}
}

func alignXamlRect(n *xamlLayoutNode, x, y, w, h, measuredW, measuredH float64) (float64, float64) {
	if strings.EqualFold(n.attr("HorizontalAlignment"), "Center") && measuredW > 0 && measuredW < w {
		x += (w - measuredW) / 2
		w = measuredW
	} else if strings.EqualFold(n.attr("HorizontalAlignment"), "Right") && measuredW > 0 && measuredW < w {
		x += w - measuredW
		w = measuredW
	}
	if strings.EqualFold(n.attr("VerticalAlignment"), "Center") && measuredH > 0 && measuredH < h {
		y += (h - measuredH) / 2
		h = measuredH
	} else if strings.EqualFold(n.attr("VerticalAlignment"), "Bottom") && measuredH > 0 && measuredH < h {
		y += h - measuredH
		h = measuredH
	}
	return x, y
}

func parseXamlThickness(value string) [4]float64 {
	var out [4]float64
	if value == "" {
		return out
	}
	parts := strings.Split(value, ",")
	vals := make([]float64, len(parts))
	for i, part := range parts {
		vals[i] = parseXamlNumber(part)
	}
	switch len(vals) {
	case 1:
		out = [4]float64{vals[0], vals[0], vals[0], vals[0]}
	case 2:
		out = [4]float64{vals[0], vals[1], vals[0], vals[1]}
	case 4:
		copy(out[:], vals)
	}
	return out
}

func parseXamlNumber(value string) float64 {
	value = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(value), "px"))
	if value == "" || strings.EqualFold(value, "Auto") || strings.Contains(value, "*") {
		return 0
	}
	n, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
		return 0
	}
	return n
}

func parseXamlInt(value string) int {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func firstPositiveNumber(value string, fallback float64) float64 {
	if n := parseXamlNumber(value); n > 0 {
		return n
	}
	return fallback
}

func xamlNodeText(n *xamlLayoutNode) string {
	if n == nil {
		return ""
	}
	text := n.attr("Text", "Content", "Header", "Title")
	if text == "" {
		text = n.Text
	}
	if strings.HasPrefix(text, "{Binding") {
		text = strings.TrimSuffix(strings.TrimPrefix(text, "{Binding"), "}")
		text = strings.TrimSpace(strings.TrimPrefix(text, "Path="))
		if text == "" {
			text = "binding"
		}
		return "‹" + text + "›"
	}
	return strings.TrimSpace(text)
}

func xamlElementFill(n *xamlLayoutNode, depth int) (color.NRGBA, bool) {
	if c, ok := parseXamlColor(n.attr("Background", "Fill")); ok {
		return c, true
	}
	switch n.Tag {
	case "Button", "ToggleButton", "CheckBox", "RadioButton", "ComboBox":
		return color.NRGBA{R: 42, G: 73, B: 110, A: 255}, true
	case "TextBox", "PasswordBox":
		return color.NRGBA{R: 35, G: 46, B: 61, A: 255}, true
	case "Image":
		return color.NRGBA{R: 20, G: 24, B: 31, A: 255}, true
	case "Border", "Rectangle":
		return color.NRGBA{R: 82, G: 87, B: 94, A: 255}, true
	case "Component", "UserControl":
		return color.NRGBA{R: 28, G: 31, B: 36, A: 255}, depth == 0
	default:
		return color.NRGBA{}, false
	}
}

func parseXamlColor(value string) (color.NRGBA, bool) {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "{") || strings.EqualFold(value, "Transparent") || value == "" {
		return color.NRGBA{}, false
	}
	if strings.HasPrefix(value, "#") {
		hex := strings.TrimPrefix(value, "#")
		if len(hex) == 3 {
			r, e1 := strconv.ParseUint(strings.Repeat(string(hex[0]), 2), 16, 8)
			g, e2 := strconv.ParseUint(strings.Repeat(string(hex[1]), 2), 16, 8)
			b, e3 := strconv.ParseUint(strings.Repeat(string(hex[2]), 2), 16, 8)
			if e1 == nil && e2 == nil && e3 == nil {
				return color.NRGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 255}, true
			}
		}
		if len(hex) == 6 || len(hex) == 8 {
			var a uint64 = 255
			var off = 0
			if len(hex) == 8 {
				a, _ = strconv.ParseUint(hex[:2], 16, 8)
				off = 2
			}
			r, e1 := strconv.ParseUint(hex[off:off+2], 16, 8)
			g, e2 := strconv.ParseUint(hex[off+2:off+4], 16, 8)
			b, e3 := strconv.ParseUint(hex[off+4:off+6], 16, 8)
			if e1 == nil && e2 == nil && e3 == nil {
				return color.NRGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: uint8(a)}, true
			}
		}
	}
	colors := map[string]color.NRGBA{
		"black":   {A: 255},
		"white":   {R: 255, G: 255, B: 255, A: 255},
		"red":     {R: 255, A: 255},
		"green":   {G: 128, A: 255},
		"blue":    {B: 255, A: 255},
		"gray":    {R: 128, G: 128, B: 128, A: 255},
		"grey":    {R: 128, G: 128, B: 128, A: 255},
		"yellow":  {R: 255, G: 255, A: 255},
		"magenta": {R: 255, B: 255, A: 255},
		"cyan":    {G: 255, B: 255, A: 255},
	}
	c, ok := colors[strings.ToLower(value)]
	return c, ok
}

func drawXamlLayoutElement(dl *imgui.DrawList, element xamlLayoutElement, origin imgui.Vec2, scale float64, outlines, showBindings bool) {
	n := element.Node
	if n == nil || element.W <= 0 || element.H <= 0 {
		return
	}
	minPos := imgui.NewVec2(float32(float64(origin.X)+element.X*scale), float32(float64(origin.Y)+element.Y*scale))
	maxPos := imgui.NewVec2(float32(float64(origin.X)+(element.X+element.W)*scale), float32(float64(origin.Y)+(element.Y+element.H)*scale))
	if maxPos.X-minPos.X < 1 || maxPos.Y-minPos.Y < 1 {
		return
	}
	fill, hasFill := xamlElementFill(n, element.Depth)
	if hasFill {
		dl.AddRectFilled(minPos, maxPos, imgui.ColorU32Vec4(imgui.NewVec4(float32(fill.R)/255, float32(fill.G)/255, float32(fill.B)/255, float32(fill.A)/255)))
	}
	if outlines || hasFill || n.Tag == "TextBlock" || n.Tag == "Image" {
		outline := imgui.ColorConvertFloat4ToU32(imgui.NewVec4(0.72, 0.79, 0.88, 0.62))
		dl.AddRectV(minPos, maxPos, outline, 0, 0, imgui.DrawFlagsNone)
	}

	text := xamlNodeText(n)
	if strings.HasPrefix(text, "‹") && !showBindings {
		text = ""
	}
	if n.Tag == "Image" {
		text = "IMAGE"
		if source := n.attr("Source"); source != "" && showBindings {
			if strings.HasPrefix(source, "{") {
				source = xamlNodeText(&xamlLayoutNode{Attrs: map[string]string{"Text": source}})
			}
			text += " " + truncateXamlLabel(source, 32)
		}
	} else if text == "" && outlines && !isPanelXamlTag(n.Tag) {
		text = n.Tag
	}
	if text == "" || maxPos.X-minPos.X < 18 || maxPos.Y-minPos.Y < 11 {
		return
	}
	fontSize := float32(firstPositiveNumber(n.attr("FontSize"), 14) * scale)
	fontSize = max(8, min(fontSize, 24))
	maxW := maxPos.X - minPos.X - 8
	if maxW < 8 {
		return
	}
	if len([]rune(text)) > 60 {
		text = truncateXamlLabel(text, 60)
	}
	textPos := minPos.Add(imgui.NewVec2(4, 3))
	dl.AddTextFontPtr(imgui.CurrentFont(), fontSize, textPos, imgui.ColorU32Vec4(imgui.NewVec4(0.94, 0.95, 0.97, 1)), text)
}

func truncateXamlLabel(text string, maxRunes int) string {
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	return string(runes[:max(1, maxRunes-1)]) + "…"
}
