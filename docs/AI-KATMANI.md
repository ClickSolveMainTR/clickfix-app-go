# AI katmanı: mevcut durum ve hedef (CF-272)

Bu not ClickFix'in AI katmanını, örnek alınan messora-app-go yapısına (sağlayıcı ve model kısıtı yok, MCP ile asistan aynı araç katmanında) yaklaştırma planıdır. Örnek repo: `furkanmeclis/messora-app-go`, yollar `apps/backend/internal/` altında (`modules/ai/{ai,errors,service}.go`, `modules/mcp/{tools,catalogue,invoke}.go`, `platform/apiguard/guard.go`, `modules/assistant/run.go`).

Kural: her adım davranışı değiştirmeyen küçük bir PR'dır. CF-262..CF-266 ile düzeltilen müşteri cevap akışı (soru sorma, kısmi cevap, devir, bozuk Türkçe harf onarımı) ve testleri korunur.

## 1. Mevcut durum

### Sağlayıcı ve model

| Konu | Nerede | Durum |
|------|--------|-------|
| Sağlayıcı arayüzü | `backend/internal/platform/ai/ai.go` (`Provider`: `Generate`, `Stream`) | Sağlayıcıdan bağımsız `Request`/`Result`/`Tool`/`Turn` tipleri zaten var. |
| Uyarlayıcılar | `platform/ai/provider.go`, `anthropic.go`, `openai.go` | Tek `HTTPProvider`, `Kind` alanına göre Anthropic SDK'sı veya OpenAI uyumlu SDK. Yeniden deneme, boyut sınırı ve ret eşleme ortak middleware'de. |
| Yedek sağlayıcı | `platform/ai/failover.go` | Sıralı zincir; 429/500/502/503/504/529, bağlantı hatası ve zaman aşımında, akışta metin çıkmadıysa. Her deneme kalan sürenin en çok %60'ını alır (MCF-17). |
| Model seçimi | `backend/internal/aisystem/system.go` | Görev başına (`triage`, `reply`, `complex`) ortam değişkenleri: `AI_<GÖREV>_MODEL`, `_PROVIDER`, `_*_PRICE_MICROS`, `_FALLBACK_*`. Anthropic için model adı `claude-` ile başlamak zorunda; varsayılanlar `ai.ModelForTask` içinde sabit. |
| Gömme ve ses | `aisystem`, `aicore/usecase/embedding.go`, `transcribe.go` | Sadece OpenAI uyumlu uç; ayrı sayaçlı sarmalayıcılar. |

Kısıt: sağlayıcı listesi kapalı (Anthropic ve OpenAI uyumlu); model ve fiyat ortam değişkeninde, tarih aralığı yok; yedek zinciri tek yönlü.

### Çağrı girişleri

Sağlayıcıyı doğrudan çağıran iki giriş var; ikisi de `ai.Route` haritasını paylaşır:

1. `modules/aicore/usecase/service.go` `Service.RunAgent`: müşteri cevabı, triage, copilot, aiagents, aimemory. Politika (`ai_policies`), maskeleme, guard, RAG, rezervasyon (`ai_runs` + kredi), sonuçta `Finish`.
2. `modules/assistant/platformai.go` `PlatformAI.Run`: panel asistanı ve rehber taslağı. Organizasyon cüzdanına dokunmaz; `assistant_usage` tablosuna yazar.

### Kullanım ve maliyet

- `ai_runs`: çalışma başına bir satır (rezerve ve gerçekleşen token, maliyet, kredi, durum, hata kodu). Bir çalışma birden çok sağlayıcı çağrısı içerebilir (araç turları, devam ettirme, yapısal onarım, yedek sağlayıcı); bunlar toplanmış tek satırdır.
- `assistant_usage`: asistan turu başına bir satır, aynı toplama.
- Maliyet: `ai.Route.ResultCost`, fiyatlar ortam değişkeninden; önbellek okuma/yazma token'ları ayrı fiyatlanabiliyor.
- Hatalar: sentinel'ler (`ErrUnavailable`, `ErrRefused`, `ErrTruncated`, `ErrInvalidOutput`, `ErrNotConfigured`) ve HTTP durumunu taşıyan `*Rejected`. Hata türü (hız sınırı, kota, kimlik, aşırı yük) ayrılmıyordu; kayıtlarda `AI_PROVIDER_REJECTED` gibi kaba kodlar var.

### Araçlar, MCP ve yetki

- **Yetenek kaydı** `platform/capability`: modüller (`modules/*/capabilities.go`, ~110 yetenek) kendi araçlarını bir kez tanımlar: ad, izin, giriş şeması, tür (read/write/destructive), gizli alanlar, yüzeyler (web, mobile, platform, widget, mcp). 44 tanesi tek bir `/v1/tenant` çağrısı olan `Endpoint` ile tanımlı; diğerleri Go kodunda `Apply` yazıyor.
- **Süreç içi çağrı** `platform/apibridge`: araç, kullanıcının kimliğiyle kısa ömürlü bir token basıp API router'ını `ServeHTTP` ile çağırır. Route kendi izin, entitlement, doğrulama ve denetim kaydını uygular.
- **Asistan** `modules/assistant`: okuma yetenekleri araç olarak hemen çalışır; yazanlar öneri kartı olur, kullanıcı onaylayınca `capability_run.go` uygular.
- **MCP** `modules/mcp` + `modules/mcpauth`: `mcp` yüzeyindeki yetenekler araçtır (`catalog.go`); liste izinlere ve `mcp:write` kapsamına göre süzülür; çağrı denetim kaydına yazılır (`audit.go`).
- **Müşteri ajanı araçları** `modules/aiagents/usecase/tools.go`: ayrı bir küme. Sabit iç araçlar (not, atama, etiket, durum; onay gerekir) ve organizasyonun tanımladığı HTTP araçları (`ai_tools`). Yetenek kaydını kullanmıyor.
- `modules/publicapi/capabilities.go`, `autoreply`: AI çağırmıyor; `publicapi` yetenek kaydına araç ekliyor, `autoreply` kural tabanlı.

Sonuç: ClickFix'te "asistan ve MCP aynı tanımı paylaşır" ilkesi zaten büyük ölçüde var (yetenek kaydı + apibridge). Örnekten farkı: şema elle yazılıyor ve OpenAPI'ye bağlı değil, yetkinin bir kısmı (`Catalog.Allowed`, `Capability.Allowed`) route'tan önce ikinci kez kontrol ediliyor, müşteri ajanı araçları ayrı bir kümede.

## 2. Hedef

### Model katmanı

- **Arayüz:** `ai.Provider` (`Generate`, `Stream`) kalır; adı belgede `Client` olarak geçer. Yeni sağlayıcı yeni bir uyarlayıcıdır (Gemini, DeepSeek; OpenAI uyumlu olanlar `OPENAI_BASE_URL` ile zaten çalışır). Testler için sahte istemci paket içinde.
- **Tek Service girişi:** `aicore.Service` ve `PlatformAI` tek bir `ai` servisinin iki kullanımı olur. Sıra: plan/politika → sağlayıcı ve model çözümü → kredi/bütçe → çağrı → hata türü → kullanım kaydı. Cüzdandan düşme kuralı (organizasyon kredisi mi, platform maliyeti mi) çağrının bir alanıdır, ayrı kod yolu değil.
- **Türlenmiş hatalar:** `rate_limited`, `quota_exceeded`, `auth`, `overloaded`, `unavailable`, `bad_request`, `refusal`, `truncated`, `invalid_output`, `not_configured`, `canceled`. `ai.KindOf`, `ai.IsRetryable`, `ai.RetryAfterOf`. Mevcut sentinel'ler ve `NotAccepted` aynen kalır.
- **Çağrı başına kullanım kaydı:** her HTTP model çağrısı için tek kayıt (başarısız ve reddedilenler dahil): iz kimliği (run uuid), organizasyon, amaç, sağlayıcı, model, token'lar (önbellek okuma ve yazma ayrı), gecikme, hata türü. `ai_runs` ve `assistant_usage` çalışma özetidir; çağrı kaydı ayrıntıdır.
- **Fiyat:** ortam değişkeni yerine tarih aralıklı fiyat tablosu (sağlayıcı, model, geçerlilik başlangıcı ve bitişi). Fiyatı olmayan model çalışmaz (bugünkü kural korunur).
- **Model kısıtı yok:** `claude-` önek şartı ve sabit varsayılanlar ayara taşınır; görev → (sağlayıcı, model, yedek) eşlemesi ayardan okunur.
- **Yeniden deneme:** SDK'ların kendi denemeleri kapalı (zaten öyle). Akış dışı işlerde (batch) yeniden denemeye kuyruk işçisi `IsRetryable`/`RetryAfterOf` ile karar verir.

### Araç katmanı

- **Tek katalog, OpenAPI'ye bağlı:** her yetenek bir OpenAPI `operationId`'sine bağlanır. `Endpoint` yetenekleri için yöntem + yol zaten var; `operationId` açılışta çözülür, yoksa uygulama açılmaz ve test düşer. Giriş şeması uzun vadede OpenAPI'deki istek şemasından türetilir (elle yazılan şema daraltma olarak kalabilir).
- **Süreç içi Invoke:** `apibridge` korunur. Router `net/http` `ServeMux` olduğundan (chi değil) dış isteğin route bilgisi context'ten sızmaz; gövdesiz istekte `http.NewRequest` zaten `http.NoBody` verir; sonuç boyutu sınırlı (`MaxResultBytes`).
- **Yetki guard'a delege:** izin, entitlement, doğrulama, hız sınırı, idempotency ve denetim route'ta kalır. Katalogdaki süzme sadece listeyi kısaltır, yetkinin kaynağı değildir.
- **İnsan onayı:** asistanda yazan ve silen araçlar bekleyen öneri olur, üye onaylayınca çalışır (bugünkü davranış). MCP'de onayı istemci ister; yazma `mcp:write` ister.
- **Kritik işlemler araç olmaz:** silme, roller, API anahtarları, ödeme, güvenlik ayarları. Bir test bu listeyi korur.
- **Bütçe:** bir asistan çalışması en çok 8 model çağrısı, 600.000 token ve 4 dakika.
- **Müşteri ajanı:** sabit iç araçlar (not, atama, etiket, durum) yetenek kaydına taşınır; organizasyonun HTTP araçları ayrı kalır (dış sistem çağrısı, API'nin parçası değil).

## 3. Geçiş planı

Her satır bir PR; hepsi `work` dalına, `Refs #419`.

1. **Hata türleri ve çağrı başına kullanım** (birleşti, #421). `platform/ai/errors.go` (`ErrorKind`, `KindOf`, `IsRetryable`, `RetryAfterOf`, `Rejected.RetryAfter`), `platform/ai/usage.go` (`CallRecord`, `UsageSink`, `LogUsage`, `WithCallScope`). `HTTPProvider` her `Generate` denemesi ve her `Stream` için kaydı sink'e verir; `aisystem` ilk sink olarak yapılandırılmış log satırını (`ai_call_usage`) bağlar. Şema, API ve cevap akışı değişmez.
2. **Katalog → operationId.** (İlk parça birleşti, #422: çağrıların operationId'ye çözüldüğünü doğrulayan test.) Her `Endpoint` yeteneği için OpenAPI'de yöntem + yol + `operationId` bulunur; bulunmazsa test düşer. Yeteneğe `OperationID` alanı eklenir, MCP araç açıklamasına girer. Kritik işlem listesi testi.
3. **Kullanım tablosu.** (İlk PR birleşti, #427: `000266_ai_usage`, `aicore/repository.UsageSink`; yazma arka planda, log satırı kalır.) `ai_usage` migration'ı (numara `work` ve açık PR'lardaki en büyükten büyük), sqlc sorgusu, `LogUsage` yerine veritabanı sink'i. Platform raporu `assistant_usage` + `ai_runs` yerine bu tablodan okur (ayrı PR).
4. **Tek Service.** (İlk parça birleşti, #429: `ai.Invoke`. İkinci parça birleşti, #433: son kontroller ortak `ai.CheckAnswer` ve `Route.Label`'da; dönen hata türleri ve kayıtlar değişmedi.) `PlatformAI.Run` ve `aicore.Service.RunAgent` ortak bir `ai.Service.Call` üzerinden geçer; cüzdan/platform maliyeti çağrı alanı olur. Önce `PlatformAI` taşınır (daha basit), sonra `RunAgent`'ın sağlayıcı çağrı kısmı.
5. **Fiyat tablosu ve model ayarı.** (İlk parça: `000268_ai_model_prices` ve `aicore/repository.PriceReader` — geçerli fiyat ve `ai_usage` için tahmini maliyet raporu. Yalnız raporlanan veri: kredi, bütçe ve model seçimi ortam değişkenlerinde kalır; tabloya kayıt eklenmez.) Tarih aralıklı fiyatlar, görev → model eşlemesi ayardan; ortam değişkenleri ilk değer (seed) olarak kalır. Platform ayar ekranında küçük bir form.
6. **Ek sağlayıcılar.** (İlk parça: yedek zinciri sıralı listeye dönüştü, `ai.Failover{Primary, Fallbacks []Fallback}`. Her yedek kendi modeli ve sağlayıcı adıyla, yalnız öncekinin açık aşırı yük reddinden (429/503/529; MCF-17 ile 500/502/504, bağlantı hatası ve zaman aşımı da) sonra ve akışta metin çıkmadan denenir; `Route.Restrict` onaylı olmayan yedekleri sırayı bozmadan atar. Bugünkü tek yedekle (Anthropic → OpenAI) davranış aynı.) İkinci parça: Gemini ve DeepSeek uyarlayıcıları (`ai.NewOpenAICompatible`), OpenAI uyumlu uçlarından yalnız sohbet için. Anahtarı (`GEMINI_API_KEY`, `DEEPSEEK_API_KEY`) verilmedikçe ve bir görev `AI_<TASK>_PROVIDER=gemini|deepseek` ile seçmedikçe kapalı; görev adlandırıp anahtar yoksa o görevin rotası olmaz. DeepSeek JSON şeması almadığı için şema talimata eklenir ve `json_object` istenir; cevap her sağlayıcıdaki gibi doğrulanır. Gömme ve ses yazıya çevirme OpenAI'de kalır. İş yönetiminin onaylanabilir sağlayıcı listesi (TMS-72) değişmedi; bu sağlayıcılar iş verisi için onaylanamaz. Üçüncü parça: zincir ayardan kurulur. `AI_<TASK>_FALLBACKS=sağlayıcı:model:giriş_fiyatı:çıkış_fiyatı,...` (fiyatlar mikro birim) görevin tek yedeğinin yerine sıralı bir zincir koyar. Boşsa bugünkü davranış aynen sürer. Kurallar: anahtarı olmayan sağlayıcı ya da fiyatı eksik giriş atlanır, diğerleri sırasını korur. Bozuk yazım listeyi tümden geçersiz kılar ve görev eski hâliyle kalır. Görevin kendi fiyatı yoksa zincir kurulmaz. Görev zincirdeki en yüksek fiyattan ücretlenir ve önbellek fiyatları sıfırlanır; tek yedekteki kuralın aynısıdır, böylece hiçbir yedek maliyetinin altında faturalanmaz. Fiyat tablosundan (000268) üst sınır okumak sonraki adımdır; tablo bugün yalnız raporlama içindir.
7. **Müşteri ajanı iç araçları** yetenek kaydına taşınır.
8. **Şema OpenAPI'den.** Giriş şemaları açılışta OpenAPI'den türetilir; elle yazılanlar daraltma olarak kalır.

## 4. Riskler

- **Cevap akışı:** CF-262..266 davranışı `aicore.RunAgent` ve `platform/ai/chat.go` içinde. Adım 4'e kadar bu dosyalarda sadece etiket ve kayıt eklenir; adım 4 ayrı ve testlerle korunmuş bir PR olmalı.
- **Faturalama:** kredi düşümü ve rezervasyon `ai_runs` üzerinde. Çağrı kaydı adım 3'e kadar bilgi amaçlıdır; düşüm kaynağı değişmez. Kaynağı değiştirmek (adım 4) çift düşüm veya bedava çağrı riskidir.
- **Migration sırası:** `work` dalında 000248–000264 var; `main`'e veya `work`'e daha büyük numaralı migration girerse golang-migrate eksik ara numaraları uygulamaz. Numara her seferinde açık PR'lar ve iki dal kontrol edilerek seçilir; mümkünse `work` birleştikten sonra.
- **Kayıt hacmi:** her model çağrısı bir log satırı. Sık kanallarda hacim artar; tablo adımında saklama süresi belirlenir.
- **Sızıntı:** sağlayıcı hata metni anahtar içerebilir. `rejectionDetail` sadece hata türü ve mesajını, 300 karakterle tutar; yapılandırılmış anahtar ve anahtar biçimli metinler (`sk-…`, `AIza…`, `Bearer …`) `[redacted]` olur.
- **Yetki ikiliği:** katalog süzmesi ile route yetkisi ayrışırsa araç listede görünür ama 403 döner (güvenli taraf). Tersi olmaz, çünkü son karar route'tadır.
- **Kapsam:** TMS (`work` modülü) dosyalarına dokunulmaz.
