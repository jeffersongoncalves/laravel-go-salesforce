package salesforce_test

import (
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	"github.com/jeffersongoncalves/laravel-go-salesforce"
)

func sf() *salesforce.Client {
	cfg := salesforce.DefaultConfig()
	cfg.ClientID, cfg.ClientSecret, cfg.Username, cfg.Password, cfg.SecurityToken = "cid", "csec", "ann@acme.com", "pass", "TOK"
	return salesforce.WithConfig(cfg)
}

func newClient(t *testing.T) *laraveltest.Client {
	return laraveltest.New(t, laravel.Options{Packages: []laravel.Package{salesforce.New()}},
		laraveltest.Env(map[string]string{"CACHE_STORE": "memory"}))
}

var token = httpclienttest.JSON(map[string]any{"access_token": "00D!tok", "instance_url": "https://acme.my.salesforce.com"})

func TestSignsInOnceAndCallsTheAPI(t *testing.T) {
	client := newClient(t)
	http := httpclienttest.New(client).
		Respond("https://login.salesforce.com/*", token).
		Respond("*/query*", httpclienttest.JSON(map[string]any{"totalSize": 1, "records": []any{map[string]any{"Id": "001"}}})).
		Respond("*/sobjects/Account", httpclienttest.JSON(map[string]any{"id": "001", "success": true})).
		Respond("*", httpclienttest.Status(204))
	ctx := client.Context()
	s := sf()

	result, err := s.Query(ctx, "SELECT Id FROM Account")
	if err != nil || result["totalSize"] != float64(1) {
		t.Fatalf("result = %v, %v", result, err)
	}
	if _, err := s.SObject("Account").Create(ctx, map[string]any{"Name": "Acme"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SObject("Account").Update(ctx, "001", map[string]any{"Name": "Acme Inc"}); err != nil {
		t.Fatal(err)
	}

	sent := http.Sent()
	if len(sent) != 4 {
		t.Fatalf("sent %d requests, want one sign-in then cached", len(sent))
	}
	form, _ := url.ParseQuery(string(sent[0].Body))
	if sent[0].URL != "https://login.salesforce.com/services/oauth2/token" || !reflect.DeepEqual(form, url.Values{
		"grant_type": {"password"}, "client_id": {"cid"}, "client_secret": {"csec"}, "username": {"ann@acme.com"}, "password": {"passTOK"}}) {
		t.Errorf("sign-in = %s %v", sent[0].URL, form)
	}
	if sent[1].URL != "https://acme.my.salesforce.com/services/data/v59.0/query?q=SELECT+Id+FROM+Account" ||
		!sent[1].HasHeader("Authorization", "Bearer 00D!tok") {
		t.Errorf("sent[1] = %s %v", sent[1].URL, sent[1].Header)
	}
	if body, _ := sent[2].JSON[map[string]any](); !reflect.DeepEqual(body, map[string]any{"Name": "Acme"}) {
		t.Errorf("create = %v", body)
	}
	if sent[3].Method != "PATCH" || sent[3].URL != "https://acme.my.salesforce.com/services/data/v59.0/sobjects/Account/001" {
		t.Errorf("sent[3] = %s %s", sent[3].Method, sent[3].URL)
	}
}

func TestSignsInAgainAfterA401(t *testing.T) {
	client := newClient(t)
	http := httpclienttest.New(client).
		Respond("https://login.salesforce.com/*", token).
		Respond("*/describe", httpclienttest.NewSequence(
			httpclienttest.JSON([]any{map[string]any{"errorCode": "INVALID_SESSION_ID", "message": "Session expired"}}).WithStatus(401),
			httpclienttest.JSON(map[string]any{"name": "Contact"})))

	described, err := sf().SObject("Contact").Describe(client.Context())
	if err != nil || described["name"] != "Contact" {
		t.Fatalf("described = %v, %v", described, err)
	}
	signIns := 0
	for _, req := range http.Sent() {
		if strings.Contains(req.URL, "oauth2/token") {
			signIns++
		}
	}
	if signIns != 2 {
		t.Errorf("signed in %d times", signIns)
	}
}

func TestReportsErrors(t *testing.T) {
	client := newClient(t)
	httpclienttest.New(client).Respond("*", httpclienttest.JSON(map[string]any{
		"error": "invalid_grant", "error_description": "authentication failure"}).WithStatus(400))

	_, err := sf().Query(client.Context(), "SELECT Id FROM Lead")
	var api *salesforce.APIError
	if !errors.As(err, &api) || api.Status != 400 || api.Message != "authentication failure" {
		t.Errorf("err = %v", err)
	}
}
