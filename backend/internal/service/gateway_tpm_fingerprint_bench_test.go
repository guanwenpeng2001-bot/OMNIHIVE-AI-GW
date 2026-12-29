package service

import "testing"

func BenchmarkTPMWireFingerprint_LargeBody(b *testing.B) {
	body := make([]byte, 256*1024)
	for i := range body {
		body[i] = 'a'
	}
	b.SetBytes(int64(len(body)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchmarkStringSink = tpmWireFingerprint(7, "/v1/messages", body)
	}
}
