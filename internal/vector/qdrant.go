package vector

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/qdrant/go-client/qdrant"
)

var ErrNotFound = errors.New("faq not found")

const timeout = 10 * time.Second

type Point struct {
	ID        string
	SiteID    string
	Category  string
	Question  string
	Answer    string
	IsActive  bool
	UpdatedAt time.Time
	Vector    []float32
}

// FAQ is one help article stored in the Qdrant payload.
type FAQ struct {
	ID        string
	SiteID    string
	Category  string
	Question  string
	Answer    string
	IsActive  bool
	UpdatedAt time.Time
}

type Hit struct {
	FAQID    string
	Score    float32
	Category string
	Question string
	Answer   string
}

type Client struct {
	client     *qdrant.Client
	collection string
	dim        int
}

func New(rawURL, apiKey, collection string, dim int) (*Client, error) {
	host, port, useTLS, err := parseURL(rawURL)
	if err != nil {
		return nil, err
	}
	qc, err := qdrant.NewClient(&qdrant.Config{
		Host:                   host,
		Port:                   port,
		APIKey:                 apiKey,
		UseTLS:                 useTLS,
		PoolSize:               1,
		SkipCompatibilityCheck: true,
	})
	if err != nil {
		return nil, fmt.Errorf("qdrant connect: %w", err)
	}
	return &Client{client: qc, collection: collection, dim: dim}, nil
}

func (c *Client) Close() error {
	return c.client.Close()
}

func (c *Client) EnsureCollection(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	exists, err := c.client.CollectionExists(ctx, c.collection)
	if err != nil {
		return fmt.Errorf("qdrant collection exists: %w", err)
	}
	if exists {
		if err := c.checkDim(ctx); err != nil {
			return err
		}
	} else {
		err = c.client.CreateCollection(ctx, &qdrant.CreateCollection{
			CollectionName: c.collection,
			VectorsConfig: qdrant.NewVectorsConfig(&qdrant.VectorParams{
				Size:     uint64(c.dim),
				Distance: qdrant.Distance_Cosine,
			}),
		})
		if err != nil && !alreadyExists(err) {
			return fmt.Errorf("qdrant create collection: %w", err)
		}
	}

	if err := c.keywordIndex(ctx, "site_id"); err != nil {
		return err
	}
	_, err = c.client.CreateFieldIndex(ctx, &qdrant.CreateFieldIndexCollection{
		CollectionName: c.collection,
		FieldName:      "is_active",
		FieldType:      qdrant.PtrOf(qdrant.FieldType_FieldTypeBool),
		Wait:           qdrant.PtrOf(true),
	})
	if err != nil && !alreadyExists(err) {
		return fmt.Errorf("qdrant index is_active: %w", err)
	}
	return nil
}

func (c *Client) Ready(ctx context.Context) error {
	ok, err := c.client.CollectionExists(ctx, c.collection)
	if err != nil {
		return fmt.Errorf("qdrant: %w", err)
	}
	if !ok {
		return fmt.Errorf("qdrant collection %s is missing", c.collection)
	}
	return nil
}

func (c *Client) checkDim(ctx context.Context) error {
	info, err := c.client.GetCollectionInfo(ctx, c.collection)
	if err != nil {
		return fmt.Errorf("qdrant collection info: %w", err)
	}
	params := info.GetConfig().GetParams().GetVectorsConfig().GetParams()
	if params == nil || params.GetSize() != uint64(c.dim) {
		got := uint64(0)
		if params != nil {
			got = params.GetSize()
		}
		return fmt.Errorf("qdrant collection %s has vector size %d, want %d. Delete that collection and start again. Those vectors were built with a different embedding model", c.collection, got, c.dim)
	}
	return nil
}

func (c *Client) keywordIndex(ctx context.Context, field string) error {
	_, err := c.client.CreateFieldIndex(ctx, &qdrant.CreateFieldIndexCollection{
		CollectionName: c.collection,
		FieldName:      field,
		FieldType:      qdrant.PtrOf(qdrant.FieldType_FieldTypeKeyword),
		Wait:           qdrant.PtrOf(true),
	})
	if err != nil && !alreadyExists(err) {
		return fmt.Errorf("qdrant index %s: %w", field, err)
	}
	return nil
}

func (c *Client) Upsert(ctx context.Context, p Point) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if len(p.Vector) != c.dim {
		return fmt.Errorf("qdrant: vector dim %d, want %d", len(p.Vector), c.dim)
	}
	_, err := c.client.Upsert(ctx, &qdrant.UpsertPoints{
		CollectionName: c.collection,
		Wait:           qdrant.PtrOf(true),
		Points: []*qdrant.PointStruct{{
			Id:      qdrant.NewIDUUID(p.ID),
			Vectors: qdrant.NewVectorsDense(p.Vector),
			Payload: qdrant.NewValueMap(map[string]any{
				"faq_id":     p.ID,
				"site_id":    p.SiteID,
				"category":   p.Category,
				"question":   p.Question,
				"answer":     p.Answer,
				"is_active":  p.IsActive,
				"updated_at": p.UpdatedAt.UTC().Format(time.RFC3339Nano),
			}),
		}},
	})
	if err != nil {
		return fmt.Errorf("qdrant upsert: %w", err)
	}
	return nil
}

func (c *Client) Delete(ctx context.Context, pointID string) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	_, err := c.client.Delete(ctx, &qdrant.DeletePoints{
		CollectionName: c.collection,
		Wait:           qdrant.PtrOf(true),
		Points:         qdrant.NewPointsSelector(qdrant.NewIDUUID(pointID)),
	})
	if err != nil {
		return fmt.Errorf("qdrant delete: %w", err)
	}
	return nil
}

// Search returns the nearest active articles for one site.
func (c *Client) Search(ctx context.Context, siteID string, vec []float32, limit uint64) ([]Hit, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if limit == 0 {
		limit = 5
	}
	points, err := c.client.Query(ctx, &qdrant.QueryPoints{
		CollectionName: c.collection,
		Query:          qdrant.NewQueryDense(vec),
		Limit:          &limit,
		Filter:         activeSiteFilter(siteID),
		WithPayload:    qdrant.NewWithPayload(true),
	})
	if err != nil {
		return nil, fmt.Errorf("qdrant search: %w", err)
	}
	hits := make([]Hit, 0, len(points))
	for _, p := range points {
		if p == nil {
			continue
		}
		faqID := payloadString(p.Payload, "faq_id")
		if faqID == "" && p.Id != nil {
			faqID = p.Id.GetUuid()
		}
		hits = append(hits, Hit{
			FAQID:    faqID,
			Score:    p.Score,
			Category: payloadString(p.Payload, "category"),
			Question: payloadString(p.Payload, "question"),
			Answer:   payloadString(p.Payload, "answer"),
		})
	}
	return hits, nil
}

// Get returns one article by its point id.
func (c *Client) Get(ctx context.Context, id string) (FAQ, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	points, err := c.client.Get(ctx, &qdrant.GetPoints{
		CollectionName: c.collection,
		Ids:            []*qdrant.PointId{qdrant.NewIDUUID(id)},
		WithPayload:    qdrant.NewWithPayload(true),
	})
	if err != nil {
		return FAQ{}, fmt.Errorf("qdrant get: %w", err)
	}
	if len(points) == 0 || points[0] == nil {
		return FAQ{}, ErrNotFound
	}
	return faqFromPayload(id, points[0].Payload), nil
}

// List returns every article for one site, including inactive ones.
func (c *Client) List(ctx context.Context, siteID string) ([]FAQ, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var (
		out    []FAQ
		offset *qdrant.PointId
	)
	for page := 0; page < 50; page++ {
		limit := uint32(100)
		points, next, err := c.client.ScrollAndOffset(ctx, &qdrant.ScrollPoints{
			CollectionName: c.collection,
			Filter: &qdrant.Filter{
				Must: []*qdrant.Condition{qdrant.NewMatchKeyword("site_id", siteID)},
			},
			Limit:       &limit,
			Offset:      offset,
			WithPayload: qdrant.NewWithPayload(true),
			WithVectors: qdrant.NewWithVectors(false),
		})
		if err != nil {
			return nil, fmt.Errorf("qdrant list: %w", err)
		}
		for _, p := range points {
			if p == nil {
				continue
			}
			id := payloadString(p.Payload, "faq_id")
			if id == "" && p.Id != nil {
				id = p.Id.GetUuid()
			}
			out = append(out, faqFromPayload(id, p.Payload))
		}
		if next == nil || len(points) == 0 {
			break
		}
		offset = next
	}
	if out == nil {
		out = []FAQ{}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out, nil
}

func activeSiteFilter(siteID string) *qdrant.Filter {
	return &qdrant.Filter{
		Must: []*qdrant.Condition{
			qdrant.NewMatchKeyword("site_id", siteID),
			qdrant.NewMatchBool("is_active", true),
		},
	}
}

func faqFromPayload(id string, payload map[string]*qdrant.Value) FAQ {
	updated, _ := time.Parse(time.RFC3339Nano, payloadString(payload, "updated_at"))
	return FAQ{
		ID:        id,
		SiteID:    payloadString(payload, "site_id"),
		Category:  payloadString(payload, "category"),
		Question:  payloadString(payload, "question"),
		Answer:    payloadString(payload, "answer"),
		IsActive:  payloadActive(payload),
		UpdatedAt: updated,
	}
}

func payloadActive(payload map[string]*qdrant.Value) bool {
	if payload == nil || payload["is_active"] == nil {
		return true
	}
	return payload["is_active"].GetBoolValue()
}

func payloadString(payload map[string]*qdrant.Value, key string) string {
	if payload == nil {
		return ""
	}
	v := payload[key]
	if v == nil {
		return ""
	}
	return v.GetStringValue()
}

func parseURL(raw string) (string, int, bool, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", 0, false, fmt.Errorf("parse QDRANT_URL: %w", err)
	}
	if u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", 0, false, fmt.Errorf("QDRANT_URL must look like http://127.0.0.1:6334")
	}
	port := 6334
	if p := u.Port(); p != "" {
		port, err = strconv.Atoi(p)
		if err != nil {
			return "", 0, false, fmt.Errorf("parse QDRANT_URL port: %w", err)
		}
	}
	return u.Hostname(), port, u.Scheme == "https", nil
}

func alreadyExists(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "already exists") ||
		strings.Contains(msg, "already_exists") ||
		strings.Contains(msg, "already has")
}
