# Kod haritası (CF-292)

Bir İş Yönetimi projesine müşteri yazılımının kod deposu bağlanır ve depodan bir **modül haritası** çıkarılır. Talep ve görev bir modüle bağlanır; geliştirici, ön analiz (CF-293) ve gece ajanı (CF-295) işe nereden bakacağını buradan bilir.

## Varsayılan kapalı

- Organizasyon ayarı `work_code_settings.enabled`, varsayılan `false`. Kapalıyken ayar ucu dışındaki her uç `404 WORK_CODE_MAP_DISABLED` döner, panelde kod haritasına ait hiçbir alan görünmez ve depo okunmaz. Mevcut davranış değişmez.
- Açıp kapatmak `tenant.work.admin` ister: `PUT /v1/work/code/settings {"enabled": true}`. Değişiklik denetim kaydına (`work.config.updated`, `kind: code_map`) yazılır.
- Kapatmak haritayı silmez; yeniden açılınca geri gelir.

## Depoya erişim

- İlk sağlayıcı GitHub'dır. Depo, platformun GitHub App'i (`integrations/github`, anahtar şifreli saklanır) üzerinden okunur.
- Okuma, deponun sahibi App'i o depoya **kurduysa** mümkündür; bu kurulum müşterinin onayıdır. Kurulu değilse `422 WORK_CODE_APP_NOT_INSTALLED`.
- Her çıkarmada yalnız o depo ve yalnız `contents: read` için bir saatten kısa ömürlü kurulum anahtarı alınır. Anahtar saklanmaz.
- Okunan yalnız dosya ağacı (yollar) ve `CODEOWNERS` dosyasıdır. Kod içeriği okunmaz, saklanmaz, AI'a gitmez. İleride içerik AI'a giderse [ai.md](ai.md) kuralları geçerlidir.
- Sunucuda GitHub App yoksa `503 WORK_CODE_APP_UNAVAILABLE`; depo ya da dal okunamazsa `422 WORK_CODE_REPOSITORY_UNREADABLE`.

## Modül haritası

- Çıkarma kural tabanlıdır, AI kullanmaz (`backend/internal/modules/work/codemap`): `modules`, `features`, `packages`, `apps`, `services`, `plugins`, `domains`, `components`, `libs`, `cmd` gibi klasörlerin doğrudan alt klasörleri birer modüldür; yoksa kök klasörler alınır. Gizli klasörler, `node_modules`, `vendor`, `dist`, test ve doküman klasörleri atlanır. Sorumlular `CODEOWNERS`'tan gelir. En fazla 200 modül.
- Modül: ad, kısa açıklama, klasörler, sorumlular (`@kişi`, `@org/ekip`, e-posta). Açıklama ilk çıkarmada boştur; kişi ya da ön analiz doldurur.
- Yeniden çıkarma: kimsenin düzenlemediği çıkarılmış modüller depoyu izler (yenisi eklenir, klasörü gidenin kaydı silinir). Kişinin düzenlediği çıkarılmış modül (`edited`) ve elle eklenen modül (`manual`) korunur.

## Yetki

| İş | Gerekli |
| --- | --- |
| Haritayı görmek | Projeyi görmek (`can_view`); gizli projede gizli proje kuralları |
| Depoyu bağlamak, kaldırmak, çıkarmak, modül eklemek/düzenlemek/silmek | Projede `can_manage` |
| Görevin modülünü görmek / değiştirmek | Görevi görmek / görevi düzenlemek |
| Talebin modülünü görmek / değiştirmek | Talebi görmek (gelen kutusu izni dahil) / projede `can_edit` ve `tenant.conversations.manage` |

Seçilen modül görevin ya da talebin kendi projesine ait olmalıdır. Arşivdeki proje salt okunurdur.

## Uçlar

`GET|PUT /v1/work/code/settings`, `GET /v1/work/projects/{uuid}/code-map`, `PUT|DELETE /v1/work/projects/{uuid}/code-map/repository`, `POST /v1/work/projects/{uuid}/code-map/extract`, `POST /v1/work/projects/{uuid}/code-modules`, `PATCH|DELETE /v1/work/code-modules/{uuid}`, `GET|PUT /v1/work/tasks/{uuid}/code-module`, `GET|PUT /v1/work/requests/{uuid}/code-module`. Ayrıntı: `backend/docs/openapi.yaml`.

## Kayıt

Her değişiklik denetim kaydına yazılır: `work.projects.code_repository_linked|code_repository_unlinked|code_map_extracted`, `work.code_modules.created|updated|deleted`, `work.tasks.code_module_set`, `work.requests.code_module_set`. Tablolar kişisel veri envanterinde, `created_by`/`updated_by`/`set_by` kolonları ayrılan kişiyi anonimleştiren sorgudadır.
