package v1

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const DefaultTimeout = 100 * time.Second

var ErrUnavailable = errors.New("aisched unavailable")

type APIError struct {
	Code int
	Body string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("aisched API returned HTTP %d", e.Code)
}

// Client usa DefaultTimeout salvo que HTTPClient especifique otro timeout.
type Client struct {
	BaseURL    string
	HTTPClient *http.Client
}

func (c Client) Accounts(ctx context.Context) ([]Account, error) {
	return get[Account](ctx, c, "/v1/accounts", "")
}

func (c Client) Capacity(ctx context.Context, account string) ([]Capacity, error) {
	return get[Capacity](ctx, c, "/v1/capacity", account)
}

func (c Client) Resets(ctx context.Context, account string) ([]ResetInventory, error) {
	return get[ResetInventory](ctx, c, "/v1/resets", account)
}

func (c Client) Risk(ctx context.Context) ([]AccountRisk, error) {
	return get[AccountRisk](ctx, c, "/v1/risk", "")
}

func (c Client) Fit(ctx context.Context, input FitRequest) (FitResponse, error) {
	result, _, err := post[FitResponse](ctx, c, "/v1/fit", input)
	return result, err
}

func (c Client) HoldReservation(ctx context.Context, r ReservationRequest) (ReservationResponse, error) {
	result, _, err := post[ReservationResponse](ctx, c, "/v1/reservations", r)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Code == http.StatusConflict {
		var conflict ReservationResponse
		if json.Unmarshal([]byte(apiErr.Body), &conflict) == nil {
			return conflict, err
		}
	}
	return result, err
}

func (c Client) ReleaseReservation(ctx context.Context, id string) (Reservation, error) {
	if strings.TrimSpace(id) == "" {
		return Reservation{}, errors.New("reservation id is required")
	}
	segment := url.PathEscape(id)
	// Escapar también los segmentos que el enrutador normaliza.
	if segment == "." || segment == ".." {
		segment = strings.ReplaceAll(segment, ".", "%2E")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.endpoint("/v1/reservations/"+segment), nil)
	if err != nil {
		return Reservation{}, err
	}
	result, _, err := do[Reservation](c, request)
	return result, err
}

func (c Client) Reservations(ctx context.Context, account string) ([]Reservation, error) {
	return get[Reservation](ctx, c, "/v1/reservations", account)
}

// RecordConsumption indica si el servidor creó el evento (HTTP 201).
func (c Client) RecordConsumption(ctx context.Context, r ConsumptionRequest) (Consumption, bool, error) {
	result, status, err := post[Consumption](ctx, c, "/v1/consumption", r)
	return result, err == nil && status == http.StatusCreated, err
}

func (c Client) Consumption(ctx context.Context, q ConsumptionQuery) ([]Consumption, error) {
	if err := q.Validate(); err != nil {
		return nil, err
	}
	query := accountQuery(q.Account)
	if q.From != nil {
		query.Set("from", q.From.UTC().Format(time.RFC3339Nano))
	}
	if q.To != nil {
		query.Set("to", q.To.UTC().Format(time.RFC3339Nano))
	}
	if q.Limit != 0 {
		query.Set("limit", strconv.Itoa(q.Limit))
	}
	return getQuery[Consumption](ctx, c, "/v1/consumption", query)
}

func (c Client) endpoint(path string) string {
	return strings.TrimRight(c.BaseURL, "/") + path
}

func post[T any](ctx context.Context, c Client, path string, input interface{ Validate() error }) (T, int, error) {
	var zero T
	if err := input.Validate(); err != nil {
		return zero, 0, err
	}
	body, err := json.Marshal(input)
	if err != nil {
		return zero, 0, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint(path), bytes.NewReader(body))
	if err != nil {
		return zero, 0, err
	}
	request.Header.Set("Content-Type", "application/json")
	return do[T](c, request)
}

func get[T any](ctx context.Context, c Client, path, account string) ([]T, error) {
	return getQuery[T](ctx, c, path, accountQuery(account))
}

func accountQuery(account string) url.Values {
	query := make(url.Values)
	if account != "" {
		query.Set("account", account)
	}
	return query
}

func getQuery[T any](ctx context.Context, c Client, path string, query url.Values) ([]T, error) {
	endpoint := c.endpoint(path)
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	result, _, err := do[[]T](c, request)
	return result, err
}

func do[T any](c Client, request *http.Request) (T, int, error) {
	var result T
	request.Header.Set("Accept", "application/json")

	var client http.Client
	if c.HTTPClient != nil {
		client = *c.HTTPClient
	}
	if client.Timeout == 0 {
		client.Timeout = DefaultTimeout
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		return result, 0, ErrUnavailable
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return result, response.StatusCode, &APIError{Code: response.StatusCode, Body: string(body)}
	}
	if err != nil {
		return result, response.StatusCode, ErrUnavailable
	}
	if err := json.Unmarshal(body, &result); err != nil {
		var zero T
		return zero, response.StatusCode, fmt.Errorf("invalid aisched API response: %w", err)
	}
	return result, response.StatusCode, nil
}
