# İş Yönetimi modülü (TMS)

İş Yönetimi, ClickFix'in proje, görev, planlama, doküman, sohbet ve destek işlerini tek yerde toplayan modülüdür. Görev kodları `TMS-<n>`'dir; kod içindeki adı `work`'tür.

Bu belge modülde çalışan herkes içindir. Önce bunu, sonra repo kökündeki `AGENTS.md`'yi okuyun.

## Temel kararlar

- **Altyapı ClickFix'in kendisidir.** Ayrı repo, ayrı servis ya da ayrı veritabanı yoktur. Go modüler monolit, PostgreSQL + sqlc + golang-migrate, OpenAPI + üretilmiş TS tipleri, asynq kuyruğu, outbox, Centrifugo, Meilisearch, S3 depolama ve mevcut Next.js uygulaması kullanılır. TMS teknik paketindeki chi, goose, orval, OrbynAdmin, Plate ve Genkit seçimleri geçersizdir; karşılıkları ClickFix'te zaten vardır. Tek istisna ortak düzenlemenin `collab` servisidir (TMS-37): Yjs belgelerini Node tutar, yetki ve kayıt yine Go'dadır ([gorevler.md](gorevler.md#ortak-düzenleme)).
- **Modül çok kiracılıdır.** Her organizasyon modülü ayrı açar. Tüm tablolar `organization_id` taşır, tüm uçlar `orgctx` kapsamında çalışır. Paketteki "tek şirket" ifadeleri "bir organizasyon" olarak okunur.
- **Var olanı yeniden yazmayın.** Her issue'nun "ClickFix'te başlangıç noktası" bölümü genişletilecek kodu gösterir. Talepler mevcut konuşmalar (`conversations`) üzerine kurulur; SLA, e-posta kanalı, bildirimler, ekler, otomasyon, MCP ve AI katmanı genişletilir.
- **Modül organizasyon başına açılır.** Her `/v1/work` ucu `moduleGate`'ten geçer: modül (`work` özelliği) kapalı organizasyonda cevap `404`'tür. Panel menüsü ve mobildeki giriş noktaları da `GET /v1/work` başarılı değilse gizlenir.
- **Yetki iki katmanlıdır.** Dış kapı organizasyon izinleridir (`tenant.work.access`; modül yönetimi için `tenant.work.admin`). İçeride departman, alt ekip ve proje kapsamlı tek bir `Check` çalışır (F2.1, `backend/internal/modules/work/authz`). Varsayılan cevap hayırdır, verilen yetkiler birleşir, gizli projede miras durur. Birden çok projeyi listeleyen uçlar (takvim, yönlendirilen görevler, görevlerim) projeleri `ListObjects` ile süzer; kullanıcının görmediği gizli projeden kayıt dönmez.

## Adlandırma

| Ne | Kural |
| --- | --- |
| Backend paketi | `backend/internal/modules/work/...` |
| Tablolar | `work_` ön eki (ör. `work_projects`, `work_tasks`) |
| Uçlar | `/v1/work/...`, `backend/docs/openapi.yaml`'a aynı PR'da eklenir |
| İzin slug'ları | `tenant.work.` ön eki (ör. `tenant.work.access`); migration + `internal/platform/rbac` + `frontend/src/config/permissions.ts` (mobilde `mobile/src/core/auth/permissions.ts`) |
| Olaylar | `work.<varlık>.<fiil>` (ör. `work.task.updated`, `backend/internal/platform/events/work.go`) |
| Denetim ve etkinlik kaydı | `work.<kaynak>.<fiil>`, kaynak çoğul (ör. `work.tasks.created`) |
| Frontend | `frontend/src/app/(cms)/work/...`, `frontend/src/features/work/...` |
| Mobil | `mobile/src/features/work/...`; ekranlar `mobile/src/app/(app)/(org)/...` altında |
| Metinler | `frontend/src/locales/{tr,en}/work.json`; mobilde `mobile/src/core/i18n/locales/{tr,en}/work.json` |

## Ortak bitti şartı

Her görev şunlarla biter; issue'larda tekrar yazılmaz:

1. Migration (up ve down) ve sqlc sorguları; üretilmiş kod güncel.
2. OpenAPI uçları; `cd frontend && pnpm api:generate` ve `cd mobile && npm ci && npm run api:generate` çalıştırılmış.
3. Organizasyon kapsamı: başka organizasyonun verisi hiçbir uçta dönmez.
4. Her uçta yetki kontrolü (F2.1 hazır olana kadar organizasyon izni).
5. Değişiklik yapan her işlem denetim kaydına yazılır ([denetim.md](denetim.md)). Toplu silme veya yetki verme sayılacak bir işlemse alarm kuralına da eklenir ([veri-ihlali.md](veri-ihlali.md)).
6. Her değişiklik outbox'a alan olayı yazar: id, sürüm, değişen alanlar; hassas alan taşımaz.
7. Tüm metinler TR ve EN; `cd frontend && pnpm i18n:check` geçer. Mobil değiştiyse `cd mobile && npm run i18n:check` da geçer.
8. Testler: usecase birim testleri ve en az bir organizasyon izolasyonu testi.
9. Yeni tablo kişisel veri envanterine yazılmış ([kisisel-veri.md](kisisel-veri.md)). `users`'a bağlı yeni kolon, ayrılanları anonimleştiren sorguya eklenmiş ([saklama-imha.md](saklama-imha.md)).
10. Seed: yeni varlık `cmd/seed-demo`'daki İş Yönetimi verisine eklenir.

500 kullanıcılık yük testi, bağımlılık taraması, sızma testi kontrol listesi ve bulgular: [tms-89-test-raporu.md](tms-89-test-raporu.md).

Raporlar (departman ve proje özetleri): [raporlar.md](raporlar.md).

Kod haritası (projeye kod deposu ve modül haritası, varsayılan kapalı): [kod-haritasi.md](kod-haritasi.md).

Talep ön analizi (AI önerisi, proje bazında varsayılan kapalı): [on-analiz.md](on-analiz.md).
Sabah özeti (gece gelenler, organizasyon ayarı, varsayılan kapalı): [sabah-ozeti.md](sabah-ozeti.md).
Gece ajanı (ön analizi hazır talepler için taslak PR, proje bazında varsayılan kapalı): [gece-ajani.md](gece-ajani.md).
Geciken görev bildirimi (yöneticiye anlık, organizasyon ayarı, varsayılan kapalı): [geciken-gorev.md](geciken-gorev.md).

## Çalışma akışı

1. Panodan (ClickFix projesi, `tms` etiketi) bağımlılıkları bitmiş bir issue seçin, kendinize atayın, Status'u **In Progress** yapın.
2. Güncel `work` dalından kendi çalışma dalınızı açın: `tms/<github-kullanici-adi>`. Üstlendiğiniz görevleri bu dalda biriktirebilirsiniz. Başlığı `CF-<n>: ...` olan bir issue için dal adı `cf-<n>-<kisa-ad>`'dır (repo kökündeki `AGENTS.md`).
3. PR'ı **`work` dalına** açın. Commit ve PR başlıkları görev koduyla başlar (`TMS-<n>: ...` ya da `CF-<n>: ...`); gövde `.github/pull_request_template.md` şablonuyla ("Kullanılan referanslar" bölümü zorunlu), kapattığınız her görev için `Fixes #<issue>` satırıyla.
4. Tek gerekli kontrol `ci`'dir; CI'ı kırık PR birleştirilmez. `work` dalına açılan PR'larda CI hafif modda koşar (yaklaşık 3–4 dakika; ayrıntı aşağıda). Açmadan önce `verify-changes` skill'indeki kontrolleri yerelde çalıştırın.
5. Birleştirmeyi koordinatör yapar: yalnız squash, `ci` yeşilken.
6. `work` → `main` geçişini koordinatör toplu yapar; o PR'da tam CI koşar. Issue'ları koordinatör, PR `work` dalına birleşince elle kapatır.

Yasaklar:

- `main`'e ve `work`'e doğrudan push ve force-push.
- Gerçek `.env`, anahtar, token ve müşteri verisi commit etmek.
- Commit ve PR'lara AI atıf satırı eklemek.

## CI kuralları

`.github/workflows/ci.yml` her PR'da ve `main`/`work` push'larında koşar; hangi işlerin koşacağını değişen dosyalar belirler (`changes` işi). `docs/**` ve `*.md` değişiklikleri iş tetiklemez.

Hafif mod (CF-267): tabanı `main` olmayan bir PR'da ve `work` dalına push'ta şunlar koşmaz: `security`, `sdks`, `mobile`, `php`, `laravel`, `flutter`, `desktop` ve imaj derlemesi. golangci-lint yalnız yeni bulguları raporlar; `ci.yml` değişikliği backend, frontend ve sözleşme işlerini koşturur. `main`'e açılan PR'lar, `main` push'ları, haftalık çalışma ve `ci-full` etiketli PR'lar her işi koşturur.

Bu yüzden `work` PR'ında `mobile/` değiştiyse mobil kontrolleri yerelde çalıştırıp çıktısını PR'a yazın:

```bash
cd mobile && npm ci && npx tsc --noEmit && npm run lint && npm test && npm run i18n:check
```

OpenAPI değiştiyse `cd frontend && pnpm api:generate` ve `cd mobile && npm ci && npm run api:generate` aynı değişiklikte çalıştırılır; üretilen dosyalar elle düzenlenmez.

## Mobil kapsam

Mobil uygulamada İş Yönetimi'nden yalnız "Görevlerim" listesi ve görev detayı vardır (CF-289): durum değiştirme, yorum okuma ve yazma, imzalı bağlantıyla ek açma ve etkinlik akışı. Giriş noktası "Daha fazla" menüsünün iş grubundadır; `tenant.work.access` yoksa veya modül kapalıysa görünmez. Bildirim bağlantılarından `/work` ve `/work/tasks` listeyi, `/work/tasks/{uuid}` görev detayını açar; diğer `/work/...` yolları (projeler, onaylar, kanallar) "masaüstü panelde açılır" bilgisi ve panel bağlantısı gösterir (CF-290, `mobile/src/features/push/links.ts`). Projeler, panolar, onaylar, kanallar ve ayarlar panelde kalır.

## CI kırılırsa

PR'da yeşil geçen bir değişiklik birleştikten sonra `work` dalında CI kırılırsa (conflict ya da iki PR'ın birbirini etkilemesi gibi), ilk fark eden kişi doğrudan müdahale etmez; kısa bir özetle ekip grubuna haber verir. Kimin düzelteceğine grupta hızlıca karar verilir, böylece aynı sorunla birden fazla kişi uğraşmaz. Mesai sonunda bitmemiş iş kendi dalınızda kalabilir; kırık kod ortak dala girmez.

## Engel olursa

Issue'ya `Engelli` etiketini ekleyin, nedenini yorum olarak yazın ve görev kodunu ekip grubunda paylaşın. Bağımlı olduğunuz görev bitmeden başlamayın. Arayüzü kararlaştırıp sahte veriyle ilerlemek gerekiyorsa bunu issue'da belirtin.
