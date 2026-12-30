# Sabah özeti (CF-296)

Mesai başında geliştiriciye ve proje yöneticisine gece gelen işlerin özeti gider: gece gelen talepler, hazır ön analizler ve taslak PR'lar, soru bırakan ya da yapılamayan işler, onay bekleyenler.

## Açma ve ayarlar

- Organizasyon ayarı `work_morning_summary_settings.enabled`, varsayılan `false`. Kapalıyken özet yapılmaz, bildirim gitmez, sayfa boş görünür. Mevcut davranış değişmez.
- Açıp kapatmak ve saatleri değiştirmek `tenant.work.admin` ister. Değişiklik denetim kaydına `work.config.updated` (`kind: morning_summary`) olarak düşer.
- Mesai saatleri organizasyonun saat diliminde: `start_hour` (varsayılan 9) ve `end_hour` (varsayılan 18).
- Uçlar: `GET|PUT /v1/work/morning-summary/settings`, `GET /v1/work/morning-summary`.

## Ne zaman, kime

- `app:work:morning-summary` işi 10 dakikada bir bakar. Hafta içi her gün, organizasyonun saatiyle `start_hour` geçince o günün özetini bir kez yapar (`work_morning_summaries`, organizasyon ve gün başına bir satır). Gün `end_hour`'a kadar kaçırılırsa o gün atlanır.
- **Gece:** bir önceki iş gününün `end_hour`'undan bugünün `start_hour`'una kadar. Pazartesi için cuma akşamından başlar, hafta sonu dahildir.
- Özet `tenant.work.access` sahibi her üyeye kendi erişimiyle hesaplanır. Kişinin özetinde bir şey yoksa bildirim gitmez.
- Bildirim olayı `work.morning_summary.ready` (in-app, e-posta, push; normal öncelik). Kişi bildirim tercihlerinden kapatabilir. Aynı özet için kişiye ikinci bildirim gitmez.
- Bildirim yalnız sayıları taşır: müşteri adı, konu ya da metin yoktur. Kilit ekranında da güvenlidir.

## Kim neyi görür

Satırlar sayfa açılınca kişinin o anki erişimiyle yeniden hesaplanır:

- **Talepler:** kişinin `can_edit` olduğu (geliştirici ve yönetici) arşivlenmemiş projelere gece gelen talepler. Yalnız görüntüleyen (`viewer`) üyeye gitmez. Gizli projelerde üyelik şarttır.
- **Gelen kutusu kuralı:** talepler ayrıca gelen kutusundaki görünürlük kuralına uyar (`tenant.conversations.read`; başkasına veya başka ekibe atanmış talep, `read_all` ya da katılımcılık yoksa görünmez). Gelen kutusu izni olmayan kişiye talep satırı gitmez.
- **Ön analiz** ([on-analiz.md](on-analiz.md)): durumu, soru ve kabul kriteri sayısı. "Dikkat" sayısı: başarısız olan ya da soru bırakan ön analizler.
- **Taslak PR'lar:** talebin görevlerine bağlı pull request'ler (webhook veya `work_task_git_link_add` ile, [mcp.md](mcp.md)).
- **Onay bekleyenler:** kişinin karar verebileceği bekleyen proje erişim talepleri.

Gece ajanı (CF-295) henüz yok. Yapılınca taslak PR'ları ve başarısızlık nedenleri aynı özette görünecek.
