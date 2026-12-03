// Port of Prettier 3.10.1 src/language-markdown/parse/parse-markdown.js,
// src/main/front-matter/parse.js, micromark 4.0.3 lib/constructs.js and lib/parse.js, and
// mdast-util-from-markdown's fromMarkdown entry.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// micromark is MIT licensed, Copyright (c) Titus Wormer <tituswormer@gmail.com>
// (LICENSE-micromark).
package markdown

import (
	"strings"
)

type frontMatter struct {
	language         string
	explicitLanguage *string
	value            string
	startDelimiter   string
	endDelimiter     string
	raw              string
}

func getFrontMatter(text string) *frontMatter {
	if len(text) < 3 {
		return nil
	}
	startDelimiter := text[:3]
	if startDelimiter != "---" && startDelimiter != "+++" {
		return nil
	}
	firstLineBreakIndex := strings.Index(text[3:], "\n")
	if firstLineBreakIndex == -1 {
		return nil
	}
	firstLineBreakIndex += 3
	explicitLanguage := strings.TrimSpace(text[3:firstLineBreakIndex])
	endDelimiterIndex := indexFrom(text, "\n"+startDelimiter, firstLineBreakIndex)
	language := explicitLanguage
	if language == "" {
		if startDelimiter == "+++" {
			language = "toml"
		} else {
			language = "yaml"
		}
	}
	if endDelimiterIndex == -1 && startDelimiter == "---" && language == "yaml" {
		endDelimiterIndex = indexFrom(text, "\n...", firstLineBreakIndex)
	}
	if endDelimiterIndex == -1 {
		return nil
	}
	frontMatterEndIndex := endDelimiterIndex + 1 + 3
	raw := text[:frontMatterEndIndex]
	value := ""
	if firstLineBreakIndex+1 < endDelimiterIndex {
		value = text[firstLineBreakIndex+1 : endDelimiterIndex]
	}
	fm := &frontMatter{language: language, value: value,
		startDelimiter: startDelimiter, endDelimiter: raw[len(raw)-3:], raw: raw}
	if explicitLanguage != "" {
		fm.explicitLanguage = &explicitLanguage
	}
	return fm
}

func indexFrom(s, sub string, from int) int {
	if from > len(s) {
		return -1
	}
	i := strings.Index(s[from:], sub)
	if i < 0 {
		return -1
	}
	return i + from
}

// replaceNonLineBreaksWithSpace: /[^\n]/g -> " " (per UTF-16 code unit).
func replaceNonLineBreaksWithSpace(s string) string {
	var b strings.Builder
	// Byte for byte, so that offsets after the front matter stay byte offsets.
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			b.WriteByte('\n')
		} else {
			b.WriteByte(' ')
		}
	}
	return b.String()
}

func one(c *construct) []*construct { return []*construct{c} }

func newParser() *parser {
	var all extensionRecords
	list := one(listC)
	defaults := extension{
		document: map[int][]*construct{'*': list, '+': list, '-': list, '0': list, '1': list, '2': list, '3': list,
			'4': list, '5': list, '6': list, '7': list, '8': list, '9': list, '>': one(blockQuoteC)},
		contentInitial: map[int][]*construct{'[': one(definitionC)},
		flowInitial:    map[int][]*construct{codeHT: one(codeIndentedC), codeVS: one(codeIndentedC), ' ': one(codeIndentedC)},
		flow: map[int][]*construct{'#': one(headingAtxC), '*': one(thematicBreakC), '-': {setextUnderlineC, thematicBreakC},
			'<': one(htmlFlowC), '=': one(setextUnderlineC), '_': one(thematicBreakC), '`': one(codeFencedC), '~': one(codeFencedC)},
		str: map[int][]*construct{'&': one(characterReferenceC), '\\': one(characterEscapeC)},
		text: map[int][]*construct{codeCR: one(lineEndingC), codeLF: one(lineEndingC), codeCRLF: one(lineEndingC),
			'!': one(labelStartImageC), '&': one(characterReferenceC), '*': one(attentionC), '<': {autolinkC, htmlTextC},
			'[': one(labelStartLinkC), '\\': {hardBreakEscapeC, characterEscapeC}, ']': one(labelEndC), '_': one(attentionC),
			'`': one(codeTextC)},
		insideSpan:       []*resolver{attentionC.resolveAll, textResolver},
		attentionMarkers: []int{'*', '_'},
	}
	all.add(defaults)
	all.add(gfmExtension())
	all.add(extension{flow: map[int][]*construct{'$': one(mathFlowC)}, text: map[int][]*construct{'$': one(mathTextC)}})
	all.add(extension{text: map[int][]*construct{'[': one(wikiLinkC)}})
	all.add(extension{flow: map[int][]*construct{'{': one(liquidFlowC)}, text: map[int][]*construct{'{': one(liquidTextC)}})
	all.add(extension{text: map[int][]*construct{'<': one(htmlTextPrettierC)}})
	p := &parser{lazy: map[int]bool{}}
	p.constructs.document = all.document
	p.constructs.contentInitial = all.contentInitial
	p.constructs.flowInitial = all.flowInitial
	p.constructs.flow = all.flow
	p.constructs.str = all.str
	p.constructs.text = all.text
	p.constructs.attentionMarkers = all.attentionMarkers
	p.constructs.insideSpan = all.insideSpan
	return p
}

// parseMarkdown is Prettier's parseMarkdown: the mdast root (front matter first, if any).
func parseMarkdown(text string) (root *Node, err error) {
	defer func() {
		if r := recover(); r != nil {
			if pe, ok := r.(parseError); ok {
				root, err = nil, unsupported("parser: %s", string(pe))
				return
			}
			panic(r)
		}
	}()
	fm := getFrontMatter(text)
	content := text
	if fm != nil {
		content = replaceNonLineBreaksWithSpace(fm.raw) + text[len(fm.raw):]
	}
	p := newParser()
	doc := p.create("document", nil)
	events := doc.write(preprocess(content))
	events = postprocess(events)
	root = compile(events)
	if fm != nil {
		lines := strings.Split(fm.raw, "\n")
		last := lines[len(lines)-1]
		n := &Node{Type: "frontMatter", fm: fm, Value: fm.value,
			Pos: position{pt{1, 1, 0}, pt{len(lines), utf16Len(last) + 1, len(fm.raw)}}}
		root.Children = append([]*Node{n}, root.Children...)
	}
	return root, nil
}
