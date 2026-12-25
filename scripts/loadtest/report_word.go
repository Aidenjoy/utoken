package main

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"
)

// Word 只使用内嵌的样式、页脚和原生表格，跨机重放不依赖办公软件或在线转换服务。
const wordContentTypes = `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>
<Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>
<Override PartName="/word/footer.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml"/>
</Types>`

const wordRootRels = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>
</Relationships>`

const wordDocRels = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/footer" Target="footer.xml"/>
</Relationships>`

const wordFooter = `<w:ftr xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
<w:p><w:pPr><w:pStyle w:val="Note"/><w:jc w:val="center"/></w:pPr><w:fldSimple w:instr="PAGE"><w:r><w:t>1</w:t></w:r></w:fldSimple></w:p>
</w:ftr>`

const wordStyles = `<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
<w:style w:type="paragraph" w:default="1" w:styleId="Normal">
 <w:name w:val="Normal"/><w:pPr><w:spacing w:after="120" w:line="264" w:lineRule="auto"/></w:pPr>
 <w:rPr><w:rFonts w:ascii="Times New Roman" w:hAnsi="Times New Roman" w:eastAsia="SimSun"/><w:sz w:val="24"/><w:lang w:val="en-US" w:eastAsia="zh-CN"/></w:rPr>
</w:style>
<w:style w:type="paragraph" w:styleId="Title">
 <w:name w:val="Title"/><w:basedOn w:val="Normal"/><w:pPr><w:keepNext/></w:pPr><w:rPr><w:b/><w:sz w:val="36"/></w:rPr>
</w:style>
<w:style w:type="paragraph" w:styleId="Heading1">
 <w:name w:val="heading 1"/><w:basedOn w:val="Normal"/>
 <w:pPr><w:keepNext/><w:keepLines/><w:spacing w:before="240" w:after="120"/><w:outlineLvl w:val="0"/></w:pPr>
 <w:rPr><w:b/><w:sz w:val="30"/></w:rPr>
</w:style>
<w:style w:type="paragraph" w:styleId="Heading2">
 <w:name w:val="heading 2"/><w:basedOn w:val="Heading1"/>
 <w:pPr><w:spacing w:before="200" w:after="100"/><w:outlineLvl w:val="1"/></w:pPr><w:rPr><w:sz w:val="25"/></w:rPr>
</w:style>
<w:style w:type="paragraph" w:styleId="Note">
 <w:name w:val="Note"/><w:basedOn w:val="Normal"/><w:rPr><w:color w:val="475B70"/><w:sz w:val="20"/></w:rPr>
</w:style>
<w:style w:type="paragraph" w:styleId="Cell">
 <w:name w:val="Cell"/><w:basedOn w:val="Normal"/>
 <w:pPr><w:widowControl w:val="0"/><w:spacing w:before="0" w:after="0" w:line="240" w:lineRule="auto"/></w:pPr><w:rPr><w:sz w:val="20"/></w:rPr>
</w:style>
<w:style w:type="paragraph" w:styleId="Column">
 <w:name w:val="Column"/><w:basedOn w:val="Cell"/><w:pPr><w:keepNext/></w:pPr><w:rPr><w:b/><w:color w:val="FFFFFF"/></w:rPr>
</w:style>
</w:styles>`

// writeWord 按网页报告的顺序生成可编辑的中文报告，所有数值和缺测标记原样复用。
func writeWord(s Summary, tables []reportTable) error {
	// 步骤1、先给出结论和预算，保留测试条件及停止原因，区分实测与离线测算。
	var doc bytes.Buffer
	doc.WriteString(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><w:body>`)
	wordParagraph(&doc, "Title", "left", "UToken 接单与扩容评估报告")
	wordParagraph(&doc, "Note", "left", s.Mode+"　"+s.Topology+"　"+s.Started+" 至 "+s.Finished)
	if s.Stop != "" {
		wordParagraph(&doc, "Note", "left", "结束原因　"+s.Stop)
	}
	for _, t := range tables {
		if len(t.Lines) > 0 {
			wordParagraph(&doc, "Heading1", "left", t.Title)
			for _, line := range t.Lines {
				wordParagraph(&doc, "Normal", "left", line)
			}
		}
		if len(t.Rows) == 0 || len(t.Headers) == 0 {
			continue
		}
		for _, row := range t.Rows {
			if len(row) != len(t.Headers) {
				return fmt.Errorf("Word 表格 %s 的数据列与表头不一致", t.Title)
			}
		}
		// 步骤2、宽表按业务含义拆开，重复金额或阶段和并发，方便对照同一档数据。
		switch {
		case len(t.Headers) == 15 && t.Headers[0] == "新客元/日":
			wordTable(&doc, t, t.Title, 0, 1, 2, 3, 4, 5, 6, 7)
			wordTable(&doc, t, "新老客户合计请求量与峰值负载", 0, 8, 9, 10, 11, 12, 13, 14)
		case len(t.Headers) == 14 && t.Headers[0] == "阶段":
			wordTable(&doc, t, "各阶段的业务吞吐", 0, 1, 2, 3, 4, 5, 6, 7)
			wordTable(&doc, t, "各阶段的 HTTP 吞吐与业务延迟（毫秒）", 0, 1, 8, 9, 10, 11, 12, 13)
		case len(t.Headers) == 11 && t.Headers[0] == "阶段":
			wordTable(&doc, t, "流式响应", 0, 1, 2, 3, 4, 5)
			wordTable(&doc, t, "视频任务与中转开销", 0, 1, 6, 7, 8, 9, 10)
		default:
			wordTable(&doc, t, t.Title)
		}
	}
	doc.WriteString(`<w:sectPr><w:footerReference w:type="default" r:id="rId2"/><w:pgSz w:w="12240" w:h="15840"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440" w:header="720" w:footer="720" w:gutter="0"/></w:sectPr></w:body></w:document>`)

	// 步骤3、封装本地 OOXML 部件。全部写入成功后才替换旧报告。
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	for _, part := range []struct{ name, content string }{
		{"[Content_Types].xml", wordContentTypes},
		{"_rels/.rels", wordRootRels},
		{"word/_rels/document.xml.rels", wordDocRels},
		{"word/styles.xml", wordStyles},
		{"word/footer.xml", wordFooter},
		{"word/document.xml", doc.String()},
	} {
		w, err := archive.Create(part.name)
		if err != nil {
			return err
		}
		if _, err = w.Write([]byte(part.content)); err != nil {
			return err
		}
	}
	if err := archive.Close(); err != nil {
		return err
	}
	return s.writeFile("report.docx", out.Bytes())
}

// wordParagraph 仅在文本节点写入报告数据，防止配置中的特殊字符破坏文档结构。
func wordParagraph(doc *bytes.Buffer, style, align, text string) {
	fmt.Fprintf(doc, `<w:p><w:pPr><w:pStyle w:val="%s"/><w:jc w:val="%s"/></w:pPr><w:r><w:t xml:space="preserve">`, style, align)
	_ = xml.EscapeText(doc, []byte(text))
	doc.WriteString(`</w:t></w:r></w:p>`)
}

// wordTable 将指定列排入正文宽度。省略列号时保留整表，跨页重复表头。
func wordTable(doc *bytes.Buffer, t reportTable, title string, columns ...int) {
	wordParagraph(doc, "Heading2", "left", title)
	if len(columns) == 0 {
		for i := range t.Headers {
			columns = append(columns, i)
		}
	}
	// 步骤1、按中英文显示宽度分配列宽，限制长文本的占比，避免挤压数值列。
	rows := append([][]string{t.Headers}, t.Rows...)
	widths := make([]int, len(columns))
	align := make([]string, len(columns))
	total := 0
	for i, col := range columns {
		align[i] = "right"
		for j, row := range rows {
			cell := row[col]
			if j > 0 && strings.Trim(cell, "0123456789.+-eE%/–—") != "" {
				align[i] = "left"
			}
			width := 2
			for _, r := range cell {
				width++
				if r > 127 {
					width++
				}
			}
			widths[i] = max(widths[i], min(width, 26))
		}
		total += widths[i]
	}
	// 步骤2、正文为 6.5 英寸（9360 twip），表格网格和单元格使用相同宽度。
	doc.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="9360" w:type="dxa"/>
<w:tblBorders><w:bottom w:val="single" w:sz="4" w:color="D9D9D9"/><w:insideH w:val="single" w:sz="4" w:color="D9D9D9"/></w:tblBorders>
<w:tblLayout w:type="fixed"/><w:tblCellMar><w:top w:w="50" w:type="dxa"/><w:left w:w="55" w:type="dxa"/><w:bottom w:w="50" w:type="dxa"/><w:right w:w="55" w:type="dxa"/></w:tblCellMar></w:tblPr><w:tblGrid>`)
	for i, width := range widths {
		widths[i] = 9360 * width / total
		fmt.Fprintf(doc, `<w:gridCol w:w="%d"/>`, widths[i])
	}
	doc.WriteString(`</w:tblGrid>`)
	// 步骤3、标题与首行保持在同页，后续行允许自然分页。
	for j, row := range rows {
		doc.WriteString(`<w:tr><w:trPr><w:cantSplit/>`)
		style, fill := "Cell", "FFFFFF"
		if j == 0 {
			doc.WriteString(`<w:tblHeader/>`)
			style, fill = "Column", "234768"
		} else if j%2 == 0 {
			fill = "F2F6FB"
		}
		doc.WriteString(`</w:trPr>`)
		for i, col := range columns {
			fmt.Fprintf(doc, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/><w:shd w:val="clear" w:fill="%s"/><w:vAlign w:val="center"/></w:tcPr>`, widths[i], fill)
			wordParagraph(doc, style, align[i], row[col])
			doc.WriteString(`</w:tc>`)
		}
		doc.WriteString(`</w:tr>`)
	}
	doc.WriteString(`</w:tbl>`)
}
