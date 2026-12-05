package app_test

import (
	"net/url"
	"strconv"
	"sync/atomic"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

func memberParams() dbgen.CreateUserParams {
	return dbgen.CreateUserParams{Username: "sam", DisplayName: "Sam", Role: "member", AuthSource: "jellyfin", Now: 1}
}

func mustURL(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(err)
	}
	return u
}

func jsonNum(f float64) string { return strconv.FormatInt(int64(f), 10) }

// lastBody is the last response body read by client.do (for failure messages).
var lastBody atomic.Value
