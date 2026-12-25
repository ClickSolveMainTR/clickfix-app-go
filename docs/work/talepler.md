# Talepler

Talep, bir projeye bağlanmış **mevcut konuşmadır** (TMS-46). Ayrı bir talep kaydı yoktur: talebin `uuid`'si ve numarası konuşmanınkidir; mesajlar, atama, departman, SLA ve etiketler konuşmada kalır. Bağ `work_requests` tablosundadır (migration 000280). Kod: `usecase/requests.go`, portal: `usecase/portal_requests.go`.

## Kim görür

- Talebi, **hem projeyi hem o konuşmayı gelen kutusunda** gören kişi görür. Bağlamak kimseye yeni erişim vermez; proje listesinde, kişinin gelen kutusunda göremediği talepler yoktur ve toplama katılmaz.
- Projeyi göremeyen kişiye gelen kutusunda projenin adı değil, yalnız "erişiminizin olmadığı bir projeye bağlı" bilgisi (`hidden`) döner.
- Görünmeyen talep veya proje, hiç olmayanla aynı "bulunamadı" cevabını verir.

## Uçlar

Hepsi `tenant.work.access` ve `tenant.conversations.read` ister; değiştirenler ayrıca `tenant.conversations.manage` ve projede `can_edit` ister.

| Uç | Ne yapar |
| --- | --- |
| `GET /v1/work/projects/{uuid}/requests` | Projenin talepleri. `q`, `status`, `category` ile süzülür |
| `POST /v1/work/projects/{uuid}/requests` | Müşteri adına talep açar (telefonla gelen iş gibi). Müşteriye mesaj gitmez |
| `GET /v1/work/requests/{uuid}` | Konuşmanın projesi, statüsü ve kategorisi |
| `PUT /v1/work/requests/{uuid}` | Konuşmayı projeye bağlar veya başka projeye taşır |
| `PATCH /v1/work/requests/{uuid}` | Statü ve kategori |
| `DELETE /v1/work/requests/{uuid}` | Projeden ayırır; konuşma kalır |

- Bir konuşma aynı anda tek projededir. Taşımak için iki projede de `can_edit` gerekir; eski projeyi göremeyen `409 WORK_REQUEST_LINKED` alır.
- Birleştirilmiş konuşma bağlanamaz (`409 WORK_REQUEST_MERGED`). Arşivdeki projeye talep bağlanamaz (`409 PROJECT_ARCHIVED`).
- Bağ, arada başkası tarafından değiştiyse `409 WORK_REQUEST_CHANGED` döner.
- Konuşmalar birleşince bağ, kalan konuşma bir projede değilse ona geçer. Bölünen konuşmanın yeni parçası aynı projeye girer.

Panelden talep açarken yazılan ilk not, talep açıldıktan sonra konuşmanın kendi mesaj ucuyla **iç not** olarak eklenir. Not kaydedilemezse talep açık kalır ve ekran yalnız notu yeniden dener.

## Statü ve kategori

Liste olarak [görev ayarlarındaki](yapilandirma.md) gibi miras alınırlar: `request_status` ve `request_category`.

- Statünün kategorisi `open`, `pending` veya `resolved`'dır ve konuşmanın durumuna bağlıdır (ertelenen konuşma `pending`, spam ve kapalı olanlar `resolved` sayılır).
- Talebin statüsü seçilince konuşmanın durumu da **gelen kutusunun kurallarıyla** değişir. O kurallar izin vermezse `400`, `status_uuid` / `refused` döner.
- Konuşmanın durumu gelen kutusunda değişirse talep, o durumun ilk statüsünü gösterir. Bunu veritabanındaki `work_request_status()` hesaplar; ayrıca kayıt yazılmaz.
- Başka projeye taşınınca statü ve kategori sıfırdan başlar.

## Müşteri portalı

Uçlar `/v1/work/portal/{organizasyon}/` altındadır ve yalnız okur: `projects`, `projects/{uuid}/requests`, `requests/{uuid}`, `requests/{uuid}/messages`. Yazmak ve talep açmak TMS-47'dedir.

Müşterinin görebildikleri **yalnız** `work_portal_visible_requests` view'undan okunur; yeni bir portal sorgusu da oradan okumalıdır:

- Müşteri projeye kabul edilmiş olmalı; hesabı açık, kişi engelsiz olmalıdır.
- `own` rolü kendi taleplerini görür. `all` rolü, projede veya hesapta verilmiş olsun, **kendi şirketinin** taleplerini görür; başka şirketinkini asla görmez. Şirketi olmayan müşteri yalnız kendi taleplerini görür.
- Cevapta talebin konusu, projenin adı, statü ve kategorinin adı ile müşteriye giden mesajlar bulunur. İç notlar, görevler, ekipten kişilerin adları ve gelen kutusu ayrıntıları hiç yoktur. Bunu `requests_privacy_test.go` ayrıca denetler; portala alan ekleyen değişiklik o testi de günceller.
