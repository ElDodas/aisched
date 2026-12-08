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
	if err := input.Validate(); err != nil {
		return FitResponse{}, err
	}
	body, err := json.Marshal(input)
	if err != nil {
		return FitResponse{}, err
	}
	endpoint := strings.TrimRight(c.BaseURL, "/") + "/v1/fit"
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return FitResponse{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	return do[FitResponse](c, request)
}

func get[T any](ctx context.Context, c Client, path, account string) ([]T, error) {
	endpoint := strings.TrimRight(c.BaseURL, "/") + path
	if account != "" {
		endpoint += "?" + url.Values{"account": {account}}.Encode()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	return do[[]T](c, request)
}

func do[T any](c Client, request *http.Request) (T, error) {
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
		return result, ErrUnavailable
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return result, &APIError{Code: response.StatusCode, Body: string(body)}
	}
	if err != nil {
		return result, ErrUnavailable
	}
	if err := json.Unmarshal(body, &result); err != nil {
		var zero T
		return zero, fmt.Errorf("invalid aisched API response: %w", err)
	}
	return result, nil
}
