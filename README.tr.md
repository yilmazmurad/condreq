[English](README.md) | **Türkçe**

# condreq

[![CI](https://github.com/yilmazmurad/condreq/actions/workflows/ci.yml/badge.svg)](https://github.com/yilmazmurad/condreq/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/yilmazmurad/condreq.svg)](https://pkg.go.dev/github.com/yilmazmurad/condreq)
[![Lisans: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

[RFC 9110 §13](https://www.rfc-editor.org/rfc/rfc9110#section-13)'te tanımlanan **HTTP koşullu istekleri** için bağımlılıksız bir Go kütüphanesi ve `net/http` middleware'i: ETag'ler, `304 Not Modified`, `412 Precondition Failed` ve iyimser eşzamanlılık denetimi (kayıp güncelleme önleme).

## Özellikler

- **Otomatik ETag**: `Middleware`, GET/HEAD yanıtlarını tamponlar, gövdenin SHA-256 özetinden güçlü (veya zayıf) bir ETag üretir ve istemcide güncel sürüm varsa `304 Not Modified` döner.
- **Kendi doğrulayıcılarınız**: handler'ınız `ETag` / `Last-Modified` başlığı koyarsa (ya da bir `Validator` fonksiyonu kullanırsanız) bunlar kullanılır.
- **Dört ön koşulun tamamı**: `If-Match`, `If-Unmodified-Since`, `If-None-Match`, `If-Modified-Since`; [RFC 9110 §13.2.2](https://www.rfc-editor.org/rfc/rfc9110#section-13.2.2)'deki sırayla değerlendirilir.
- **Doğru karşılaştırma**: `If-Match` / `If-Range` için güçlü, `If-None-Match` için zayıf karşılaştırma ([§8.8.3.2](https://www.rfc-editor.org/rfc/rfc9110#section-8.8.3.2)).
- **Joker `*`** ve **entity-tag listeleri** (`"a", W/"b"`, birden çok başlık satırı, boş liste elemanları).
- IMF-fixdate, RFC 850 ve asctime biçimlerinde **HTTP-date ayrıştırma**, saniye hassasiyetinde karşılaştırma.
- **Kayıp güncelleme önleme**: PUT, PATCH, DELETE için `Guard` / `Check`; koşulsuz yazmalara isteğe bağlı `428 Precondition Required` (RFC 6585); güvenli oluşturma için `If-None-Match: *`.
- **Doğru 304/412 yanıtları**: `ETag`, `Cache-Control`, `Vary`… korunur; `Content-Type`, `Content-Length` vb. kaldırılır.
- `If-Range` yardımcı fonksiyonu, akış dostu (`Flush` tamponlamayı kapatır), ayarlanabilir tampon sınırı.
- Sıfır bağımlılık, Go 1.23+, %100 test kapsamı.

## Kurulum

```sh
go get github.com/yilmazmurad/condreq
```

## Kullanım

### GET/HEAD için otomatik ETag

```go
mux := http.NewServeMux()
mux.Handle("GET /report", condreq.Middleware(reportHandler))
// Seçenekler: condreq.WithWeakETags(), condreq.WithMaxBufferSize(1<<20)
```

```
$ curl -i localhost:8080/report
HTTP/1.1 200 OK
Etag: "FYWQYmg6o5F-6Q-nmMs_xL7BbBNMrqecMDKoTHDqJo0"

$ curl -i -H 'If-None-Match: "FYWQYmg6o5F-6Q-nmMs_xL7BbBNMrqecMDKoTHDqJo0"' localhost:8080/report
HTTP/1.1 304 Not Modified
```

### `Guard` ile iyimser eşzamanlılık

```go
validator := func(r *http.Request) (condreq.State, error) {
	doc, err := db.Get(r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		return condreq.State{Missing: true}, nil
	}
	if err != nil {
		return condreq.State{}, err // -> 500 (bkz. WithErrorHandler)
	}
	return condreq.State{ETag: condreq.Strong(doc.Version), LastModified: doc.UpdatedAt}, nil
}

guard := condreq.Guard(validator, condreq.WithRequirePreconditions())
mux.Handle("/docs/{id}", guard(docHandler))
```

| İstek                                     | Sonuç |
|-------------------------------------------|-------|
| Ön koşulsuz `PUT`                         | `428 Precondition Required` |
| `PUT` + `If-Match: "<güncel>"`            | handler çalışır |
| `PUT` + `If-Match: "<eski>"`              | `412 Precondition Failed` (handler çağrılmaz) |
| Var olan kaynağa `PUT` + `If-None-Match: *` | `412` (yanlışlıkla üzerine yazma yok) |
| `GET` + `If-None-Match: "<güncel>"`       | `304 Not Modified` |

> `Guard` önce kontrol eder, sonra handler'ı çalıştırır. Eşzamanlı yazıcılar yarışabiliyorsa `Check`'i transaction içinde / kilit altında çağırın (bkz. `examples/server`) ya da sürümü depolama katmanında atomik olarak doğrulayın.

### `Check` ile satır içi kullanım

```go
func put(w http.ResponseWriter, r *http.Request) {
	mu.Lock()
	defer mu.Unlock()
	cur := store[id]
	if !condreq.Check(w, r, condreq.State{ETag: cur.ETag}) {
		return // 304 veya 412 güncel doğrulayıcılarla birlikte yazıldı
	}
	// ... güncellemeyi uygula, ardından condreq.SetValidators(w, yeniDurum)
}
```

### Düşük seviyeli API

```go
res := condreq.Evaluate(r, condreq.State{ETag: condreq.Strong("v2")}) // Proceed | NotModified | PreconditionFailed
tags, wildcard, err := condreq.ParseETagList(`"a", W/"b"`)
condreq.StrongMatch(condreq.Weak("1"), condreq.Strong("1")) // false
condreq.WeakMatch(condreq.Weak("1"), condreq.Strong("1"))   // true
t, err := condreq.ParseHTTPDate("Sunday, 06-Nov-94 08:49:37 GMT")
ok := condreq.IfRange(r, state) // Range başlığı dikkate alınmalı mı?
```

### Değerlendirme sırası (RFC 9110 §13.2.2)

1. `If-Match` varsa → yanlışsa ⇒ **412**
2. yoksa `If-Unmodified-Since` varsa (ve kaynağın tarihi biliniyorsa) → değişmişse ⇒ **412**
3. `If-None-Match` varsa → eşleşirse GET/HEAD için **304**, diğerleri için **412**
4. yoksa GET/HEAD + `If-Modified-Since` → değişmemişse ⇒ **304**
5. aksi halde istek normal işlenir.

## Örnek sunucu

```sh
go run ./examples/server
curl -i localhost:8080/hello
curl -i -X PUT -d first  -H 'If-None-Match: *'   localhost:8080/docs/a   # 201 + ETag
curl -i -X PUT -d second -H 'If-Match: "<etag>"' localhost:8080/docs/a   # 204
curl -i -X PUT -d third  -H 'If-Match: "<eski>"' localhost:8080/docs/a   # 412
curl -i -X PUT -d nope                            localhost:8080/docs/a   # 428
```

Çalıştırılabilir `Example*` fonksiyonları [pkg.go.dev](https://pkg.go.dev/github.com/yilmazmurad/condreq) üzerinde de görülebilir.

## Testler

```sh
go vet ./...
test -z "$(gofmt -l .)"
go test -race -cover ./...
```

## Lisans

[MIT](LICENSE) © Murat Yılmaz
