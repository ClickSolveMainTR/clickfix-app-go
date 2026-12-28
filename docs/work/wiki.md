# Notlar ve wiki (TMS-38)

Kişisel notlar ile departman ve proje wikileri aynı sayfadır; farkları kimin gördüğüdür. Go: `usecase/pages.go`, `handler/pages.go`; ekran: `features/work/components/wiki-space.tsx`. Tablolar: `work_pages`, `work_page_versions`, `work_page_drafts` (migration 000295). Müşteriye açık makaleler buraya değil Bilgi bankasına yazılır.

## Kim görür, kim yazar

| Alan | Ekran | Okur | Yazar |
| --- | --- | --- | --- |
| Not (`personal`) | `/work/pages` | Yalnız sahibi | Yalnız sahibi |
| Departman wikisi (`department`) | `/work/pages?department=` | Departmanın ve ekiplerinin üyeleri, departmanda `can_view` olanlar | Departmanın ve ekiplerinin üyeleri, departmanda `can_edit` olanlar |
| Proje wikisi (`project`) | Projenin **Wiki** sekmesi | Projede `can_view` olanlar | Projede `can_edit` olanlar |

- Göremeyen `404`, görüp yazamayan `403` alır. Gizli projenin wikisi projeyle birlikte gizlidir; ayrı kural yoktur.
- Notu organizasyon sahibi ve `tenant.work.admin` de göremez. Kişi organizasyondan ayrılınca notları silinir.
- Arşivli projenin wikisi okunur, değiştirilemez (`409 PROJECT_ARCHIVED`).
- **Departman üyeliği wikiyi açar.** Üyelerine rol verilmemiş departmana üye ekleyebilen herkes o wikiyi de açmış olur; [yetki.md](yetki.md#ekip-ve-departman-üyeliği) içindeki `can_manage` kuralı buna bakmaz.

## Sayfalar

- Sayfalar ağaçtır: en çok 8 düzey, bir alanda en çok 1000 sayfa. Aynı düzeydekiler başlığa göre sıralanır. Taşınan sayfa altındakilerle gider, başka alana geçemez.
- Metin Markdown'dır, en çok 100.000 karakter. Proje wikisinde `#` ile görev bağlanır. Kişi bahsetme ve dosya ekleme yoktur.
- Silinen sayfa alt sayfalarıyla çöp kutusuna gider ve hepsi birlikte geri yüklenir. Üst sayfası yoksa ya da ağaç çok derinleşecekse en üste gelir. Çöp kutusunu yalnız yazabilenler görür.
- Sayfası olan departman silinemez (`409 DEPARTMENT_IN_USE`). Yalnız çöptekiler kaldıysa departmanla birlikte kalıcı silinir.

## Sürümler

- Başlığı veya metni değiştiren her kayıt yeni sürümdür; bugünkü metin de sürümlerden biridir. Taşıma sürüm üretmez.
- **Bu sürüme dön** eski metni yeni sürüm olarak kaydeder (`restored_from`). Hiçbir sürüm silinmez, aradaki metinler geçmişte kalır.
- Yazan, gördüğü sürümü gönderir. Sayfa bu arada değiştiyse `409 WORK_PAGE_CHANGED` döner. Ekran, başkasının değiştirdiği alan sizinkiyle aynı değilse kendisi yeniden dener; aynıysa bir kez uyarır.

## Ortak düzenleme

Departman ve proje wikisi, görev açıklamasındaki ortak taslağı kullanır ([gorevler.md](gorevler.md#ortak-düzenleme)). Oturum ucu `POST /v1/work/pages/{uuid}/draft-session`, belge adı `page` ile başlar. Notlarda ortak taslak yoktur (`enabled: false`).

## Olay ve denetim

`work.page.created`, `.updated`, `.deleted`, `.restored` olayları ve aynı adlı denetim kayıtları yazılır; eski sürüme dönmenin denetim kaydı `work.page.version_restored`'dır. Başlık ve metin ikisine de girmez. Notlar olay da denetim kaydı da bırakmaz.

## Bilinen sınırlar

- Ağaç ve okunan sayfa kendiliğinden yenilenmez; sayfaya dönünce yenilenir.
- Kalıcı silme ve çöp kutusunu kendiliğinden boşaltma yoktur ([saklama-imha.md](saklama-imha.md#bilinen-sınırlar)).
- Wiki ve notlar Cmd+K aramasındadır ([yetki.md](yetki.md#arama)); MCP'de (TMS-68) henüz yoktur.
