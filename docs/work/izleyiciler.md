# Ortam izleyicileri (TMS-57)

Projenin bir ortamına (canlı, test, geliştirme) onu izleyen izleyiciler bağlanır. Ekran: proje sayfasındaki **Ortamlar** sekmesi.

| Kaynak | Ne tutulur |
| --- | --- |
| `clickfix` | Organizasyonun HTTP izleyicisi (`uptime_monitors`); son kontrol sonucu ekranda görünür |
| `uptime_kuma` | İzleyicinin Uptime Kuma'daki adı; bir projede bir ad bir kez bağlanır. Durum TMS-58 webhook'uyla gelecek |

- Görmek projeyi görmeye (`can_view`), bağlamak ve kaldırmak ayarlarını değiştirmeye (`can_edit_settings`) bağlıdır.
- ClickFix izleyicisini seçmek ayrıca izleyici ekranının izinlerini ister: `tenant.schedules.read` ve `tenant.conversations.read_all`. Bağlandıktan sonra adı ve durumu projeyi görenlere görünür, adresi görünmez.
- Ortam veya izleyici silinince bağlantı da silinir.
