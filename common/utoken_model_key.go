package common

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
)

const utokenModelKeyName = "Yun Creative"

var ErrUtokenModelKey = errors.New("utoken model credential is unavailable")

// utokenModelKey reuses or provisions a dedicated model token under the login account.
func utokenModelKey(ctx context.Context, client *http.Client, loginEndpoint string, userID int64) (string, error) {
	base := strings.TrimSuffix(loginEndpoint, "/api/user/login") + "/api/token"
	var list struct {
		Items []struct {
			ID     int64  `json:"id"`
			UserID int64  `json:"user_id"`
			Name   string `json:"name"`
		} `json:"items"`
	}
	search := base + "/search?keyword=" + url.QueryEscape(utokenModelKeyName)
	if err := utokenTokenRequest(ctx, client, http.MethodGet, search, userID, nil, &list); err != nil {
		return "", err
	}
	var tokenID int64
	for _, token := range list.Items {
		if token.UserID == userID && token.Name == utokenModelKeyName && token.ID > 0 {
			tokenID = token.ID
			break
		}
	}
	if tokenID == 0 {
		// The token uses the user's balance and upstream billing rules without a separate token quota.
		body, err := Marshal(struct {
			Name           string `json:"name"`
			ExpiresAt      int    `json:"expired_time"`
			UnlimitedQuota bool   `json:"unlimited_quota"`
		}{Name: utokenModelKeyName, ExpiresAt: -1, UnlimitedQuota: true})
		if err != nil {
			return "", ErrUtokenModelKey
		}
		var created struct {
			ID     int64 `json:"id"`
			UserID int64 `json:"user_id"`
		}
		if err := utokenTokenRequest(ctx, client, http.MethodPost, base+"/", userID, body, &created); err != nil {
			return "", err
		}
		if created.ID <= 0 || created.UserID != userID {
			return "", ErrUtokenModelKey
		}
		tokenID = created.ID
	}
	var result struct {
		Key string `json:"key"`
	}
	if err := utokenTokenRequest(ctx, client, http.MethodPost, fmt.Sprintf("%s/%d/key", base, tokenID), userID, nil, &result); err != nil {
		return "", err
	}
	key := strings.TrimSpace(result.Key)
	if key == "" {
		return "", ErrUtokenModelKey
	}
	if !strings.HasPrefix(key, "sk-") {
		key = "sk-" + key
	}
	return key, nil
}

// utokenTokenRequest sends a same-origin token API request with the upstream login session.
func utokenTokenRequest(ctx context.Context, client *http.Client, method, endpoint string, userID int64, body []byte, result any) error {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return ErrUtokenModelKey
	}
	req.Header.Set("New-Api-User", strconv.FormatInt(userID, 10))
	req.Header.Set("Accept", "application/json")
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(req)
	if err != nil {
		return ErrUtokenModelKey
	}
	defer response.Body.Close()

	payload, err := io.ReadAll(io.LimitReader(response.Body, maxUtokenLoginResponseBytes))
	if err != nil || response.StatusCode != http.StatusOK {
		return ErrUtokenModelKey
	}
	var envelope struct {
		Success bool            `json:"success"`
		Data    json.RawMessage `json:"data"`
	}
	if err := Unmarshal(payload, &envelope); err != nil || !envelope.Success {
		return ErrUtokenModelKey
	}
	if err := Unmarshal(envelope.Data, result); err != nil {
		return ErrUtokenModelKey
	}
	return nil
}
