package verify

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
)

// Protocol leads every canonical string, so a signature never matches one made for another
// protocol with the same key.
const Protocol = "ll-verify/1"

const EmptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

// Sign covers pathAndQuery exactly as sent, from the root of the website's host, so any
// change to the address on the way fails the website's check.
func Sign(key, server, method, pathAndQuery string, timestamp int64, bodySHA string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(canonical(server, method, pathAndQuery, timestamp, bodySHA)))
	return hex.EncodeToString(mac.Sum(nil))
}

func canonical(server, method, pathAndQuery string, timestamp int64, bodySHA string) string {
	return strings.Join([]string{Protocol, server, method, pathAndQuery, strconv.FormatInt(timestamp, 10), bodySHA}, "\n")
}

func contentSHA(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}
