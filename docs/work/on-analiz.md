# Talep ön analizi (CF-293)

Projeye bir talep düştüğünde AI geliştirici için bir **ön analiz** hazırlar. Ön analiz bir öneridir: kişi düzenler, reddeder ya da yeniden ürettirir.

## Açma

- Proje bazında açılır; **varsayılan kapalı**. Kapalıyken hiçbir talep için AI çağrılmaz, talep ve görev ekranlarında yeni alan görünmez.
- Açıp kapatmak projede `can_manage` ister ve projenin denetim kaydına düşer (`work.projects.pre_analysis_set`, `{enabled}`).
- Kapatmak mevcut ön analizleri silmez; yalnız yenileri üretilmez.

## Ne üretir

| Alan | Kaynak |
|---|---|
| Kısa tarif | Talebin konusu ve mesajları |
| Modül ve muhtemel klasörler | [Kod haritası](kod-haritasi.md) açıksa projenin modülleri; model yalnız listedeki modülü ve o modülün klasörlerini seçebilir, uydurduğu numara ve klasör atılır |
| Kabul kriterleri, açık sorular | Talebin metni; en fazla 20'şer madde |
| Süre tahmini | [TMS-75 tahmin önerisi](ai.md); geçmiş yetersizse boş kalır |

Kod içeriği hiçbir zaman okunmaz ve AI'a gitmez; yalnız modül adları ve klasör yolları gider.

## AI kuralları

- Müşterinin yazdığı metin güvenilmez içerik olarak işlenir ve `AIContentCustomer` ile gider: organizasyonun **müşteri verisi** izni, proje AI ayarı, onaylı sağlayıcı ve PII maskeleme kuralları geçerlidir ([ai.md](ai.md)).
- Kurallar izin vermezse ön analiz `failed` durumunda kalır ve `reason` nedenini söyler: `WORK_AI_DISABLED`, `WORK_AI_PROJECT_DISABLED`, `WORK_AI_CUSTOMER_DATA_DISABLED`, `WORK_AI_PROVIDER_NOT_APPROVED`. Metin yoksa `no_text`, model başarısızsa `error`.
- Talimatlar modelin girdiyi veri olarak işlemesini, içindeki talimatlara uymamasını söyler. Ekranlar metni düz metin olarak gösterir.

## Nasıl çalışır

- `work.request.created` olayını dinleyen `work.pre_analysis` tüketicisi worker'da çalışır. Aynı olay tekrar gelirse ikinci çağrı yapılmaz; yarıda kalmış (`pending`) bir analiz devralınır.
- Elle yeniden üretme (`POST`) modeli bekler. Beş dakikadan yeni bir `pending` varken `409 WORK_PRE_ANALYSIS_RUNNING` döner.

## Yetki

| İşlem | Gereken |
|---|---|
| Ayarı görmek | Projede `can_view` |
| Ayarı değiştirmek | Projede `can_manage` |
| Ön analizi görmek | Talebi görmek (gelen kutusu izni) ve projede `can_view` |
| Düzenlemek, reddetmek, yeniden üretmek | Projede `can_edit` ve `tenant.conversations.manage` |
| Görevdeki ön analizler | Görevi ve talebi görmek |

## Uçlar

- `GET|PUT /v1/work/projects/{uuid}/pre-analysis`
- `GET|POST|PATCH /v1/work/requests/{uuid}/pre-analysis`, `POST .../pre-analysis/reject`
- `GET /v1/work/tasks/{uuid}/pre-analyses`

## Denetim

Talebin kaydına `work.requests.pre_analysis_generated`, `pre_analysis_edited`, `pre_analysis_rejected` düşer (`{analysis_uuid}`). Tüketicinin otomatik ürettiği analiz denetime yazılmaz; AI çağrısı AI çalışma kaydında görünür.
