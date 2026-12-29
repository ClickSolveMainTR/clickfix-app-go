# Ortam izleyicileri (TMS-57)

Projenin bir ortamına (canlı, test, geliştirme) onu izleyen izleyiciler bağlanır. Ekran: proje sayfasındaki **Ortamlar** sekmesi.

| Kaynak | Ne tutulur |
| --- | --- |
| `clickfix` | Organizasyonun HTTP izleyicisi (`uptime_monitors`); son kontrol sonucu ekranda görünür |
| `uptime_kuma` | İzleyicinin Uptime Kuma'daki adı; bir projede bir ad bir kez bağlanır. Durum TMS-58 webhook'uyla gelecek |

- Görmek projeyi görmeye (`can_view`), bağlamak ve kaldırmak ayarlarını değiştirmeye (`can_edit_settings`) bağlıdır.
- ClickFix izleyicisini seçmek ayrıca izleyici ekranının izinlerini ister: `tenant.schedules.read` ve `tenant.conversations.read_all`. Bağlandıktan sonra adı ve durumu projeyi görenlere görünür, adresi görünmez.
- Ortam veya izleyici silinince bağlantı da silinir.

## Uptime Kuma bildirimi (TMS-58)

**Sağlık** sekmesinden proje için bir adres oluşturulur. Uptime Kuma'da *Webhook* bildirimi eklenir: Post URL olarak `/api/v1/webhooks/work/uptime/{uuid}`, içerik türü `application/json`, *Additional Headers* alanına `{"X-Webhook-Secret": "..."}`. Anahtar yalnız oluşturulurken gösterilir ve veritabanında özeti durur.

- Bildirimdeki izleyici adı, projede `uptime_kuma` olarak bağlanmış adla eşlenir (büyük/küçük harf ayrımı yok). Eşleşmeyen ad, deneme bildirimi, *pending* ve *maintenance* kabul edilir ve yok sayılır.
- Yalnız durum değişince geçmişe satır yazılır. İzleyici başına son 500 satır tutulur. Bilinenden eski bildirim uygulanmaz. Arşivli projede durum değişmez.
- Kesinti ve düzelme `work.monitor.down` / `work.monitor.up` olayı ve denetim kaydı üretir (TMS-59 bunları dinler). İlk bildirim "çalışıyor" ise olay üretilmez.

## Kesintide talep (TMS-59)

Proje sayfasında **Sağlık** sekmesindeki "Kesintide talep aç" kartından gelen kutusu ve müşteri kişisi seçilince açılır (proje ayar yetkisi ve konuşma yönetme izni gerekir).

- İzleyici kesinti bildirince bu kutuda `Kesinti: <izleyici> (<ortam>)` konulu bir talep açılır.
- Kesinti sürerken gelen yeni bildirimler aynı talebi kullanır.
- İzleyici düzelince talebe dahili not düşülür. Talep kendiliğinden kapanmaz.

## Heartbeat izleyicisi (TMS-60)

Web adresi olmayan servisler (yedekleme, zamanlanmış iş) için. Nöbet ekranındaki izleyici formunda **Tür: Heartbeat** seçilir. Verilen `curl` komutu serviste zamanlanmış olarak çalıştırılır. Anahtar yalnız bir kez gösterilir, kaybolursa yenilenir.

- Seçilen aralık artı 1 dakika içinde sinyal gelmezse kesinti (olay) açılır, yeni sinyal gelince kapanır.
- İlk sinyal gecikene kadar izleyici "bekliyor" görünür.
- Kontrol yaklaşık dakikada bir yapılır.
