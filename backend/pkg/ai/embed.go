package ai

import (
	"context"
	"hash/fnv"
	"math"
	"strconv"
	"strings"
	"unicode"
)

const EmbeddingDim = 256

const LexicalHashModel = "lexical-hash-v1"

type Document struct {
	Title string
	Tags  []string
	Body  string
}

const (
	titleWeight = 3.0
	tagWeight   = 2.0
	bodyWeight  = 1.0
)

type Embedder interface {
	Embed(ctx context.Context, doc Document) ([]float32, error)
	Model() string
	Dim() int
}

type LexicalEmbedder struct{}

func (LexicalEmbedder) Model() string { return LexicalHashModel }
func (LexicalEmbedder) Dim() int      { return EmbeddingDim }

func (LexicalEmbedder) Embed(_ context.Context, doc Document) ([]float32, error) {
	counts := make(map[string]float64)

	addField(counts, doc.Title, titleWeight)
	for _, tag := range doc.Tags {
		addField(counts, tag, tagWeight)
	}
	addField(counts, doc.Body, bodyWeight)

	vec := make([]float32, EmbeddingDim)
	for term, weight := range counts {

		value := 1 + math.Log(weight)

		bucket, sign := hashTerm(term)
		vec[bucket] += float32(sign * value)
	}

	normalize(vec)
	return vec, nil
}

func addField(counts map[string]float64, text string, weight float64) {
	tokens := tokenize(text)
	for i, tok := range tokens {
		counts[tok] += weight

		if i+1 < len(tokens) {
			counts[tok+"_"+tokens[i+1]] += weight
		}
	}
}

func tokenize(text string) []string {
	fields := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})

	tokens := make([]string, 0, len(fields))
	for _, f := range fields {
		if len(f) < 2 || stopwords[f] {
			continue
		}

		if _, err := strconv.Atoi(f); err == nil {
			continue
		}
		tokens = append(tokens, f)
	}
	return tokens
}

func hashTerm(term string) (int, float64) {
	h := fnv.New64a()
	_, _ = h.Write([]byte(term))
	sum := h.Sum64()

	bucket := int(sum % uint64(EmbeddingDim))
	if sum&(1<<63) != 0 {
		return bucket, -1
	}
	return bucket, 1
}

func normalize(vec []float32) {
	var sum float64
	for _, v := range vec {
		sum += float64(v) * float64(v)
	}
	if sum == 0 {
		return
	}

	inv := float32(1 / math.Sqrt(sum))
	for i := range vec {
		vec[i] *= inv
	}
}

func VectorLiteral(vec []float32) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, v := range vec {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(float64(v), 'g', -1, 32))
	}
	b.WriteByte(']')
	return b.String()
}

var stopwords = map[string]bool{
	"the": true, "and": true, "for": true, "with": true, "this": true,
	"that": true, "you": true, "your": true, "our": true, "are": true,
	"from": true, "all": true, "can": true, "has": true, "have": true,
	"will": true, "its": true, "it": true, "is": true, "of": true,
	"in": true, "on": true, "to": true, "at": true, "by": true,
	"or": true, "an": true, "as": true, "be": true, "we": true,
	"perfect": true, "great": true, "best": true, "quality": true,
	"product": true, "item": true, "made": true, "get": true,
}
