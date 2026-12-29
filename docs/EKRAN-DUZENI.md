# Ekran düzeni (CF-271)

Paneldeki (`/dashboard` çalışma alanı ve `/platform`) her ekran aynı iskeleti, başlığı, genişliği ve boşluk ölçeğini kullanır. Yeni ekran yazarken veya eskisine dokunurken bu kurala uy.

## Kabuk (değiştirme)

`AppLayout` (`frontend/src/components/layout/app-layout.tsx`) sayfa içeriğini zaten sarar:

- Yatay iç boşluk `px-4` (mobil), `md:px-6` (masaüstü); üstte `pt-2`, altta `pb-6`.
- İçerik genişliği kabuğun tamamıdır. Sayfa kendi `padding`'ini eklemez.

## Standart bileşenler

| İş | Bileşen |
|----|---------|
| Sayfa başlığı | `PageHeader` (`@/components/layout/page-header`) |
| Liste / detay / form sayfası (izin kapısıyla) | `EntityPage` (`@/components/entity`), içinde `PageHeader` kullanır |

Başka başlık bileşeni yazılmaz. Eski `SettingsPageHeader` kaldırıldı; elle yazılmış `<h1>` başlıklar `PageHeader`'a taşınır.

`PageHeader` alanları:

- `title` (zorunlu, düz metin), `description` (tek satır açıklama).
- `breadcrumbs`: detay ve alt sayfalarda zorunlu, liste sayfalarında isteğe bağlı. İlk öğe ana sayfa, son öğe bu sayfa (bağlantısız).
- `actions`: sayfanın birincil işleri (Yeni, İçe/Dışa aktar, Düzenle). Durum rozetleri de buraya konur, başlığın içine konmaz.
- `eyebrow`, `icon`: sadece karşılama/özet ekranlarında ve kayıt detayında.

## Boşluk ölçeği

- Başlık ile içerik arası ve sayfanın üst düzey blokları arası: **`gap-6` / `space-y-6` (24px)**.
- Bir bloğun içindeki parçalar (araç çubuğu ile tablo, kart ızgarası): **`gap-4` (16px)**.
- `PageHeader` dışarıya `margin` vermez; boşluğu her zaman sarmalayıcı verir.
- `EntityPage` bunu kendisi yapar: başlık ile gövde arası `gap-6`, gövdedeki bloklar arası `gap-4`.
- `space-y-8`, `gap-5` gibi ara değerler sayfa kökünde kullanılmaz.

## Genişlik

- Sayfa kökü tam genişliktir. Sayfa kökünde `mx-auto max-w-*` **kullanılmaz**; yoksa başlık diğer ekranlarla aynı hizada durmaz.
- Dar okunması gereken içerik (tek kolon ayar formu, oluşturma kartı) **kartın kendisinde** `w-full max-w-3xl` alır ve sola yaslı kalır; başlık yine tam genişliktedir.

## Sayfa türlerine göre kural

### Liste sayfası

```tsx
<EntityPage title={t("x.title")} description={t("x.description")} actions={<CreateButton />}>
  <EntityTable ... />
</EntityPage>
```

`EntityPage` kullanılamıyorsa (ör. izin kapısı başka yerde) kök `<div className="flex flex-col gap-6">` ve ilk çocuk `PageHeader` olur.

### Detay sayfası

```tsx
<EntityPage
  title={record.name}
  breadcrumbs={[
    { label: t("layout.breadcrumb_home"), href: routes.cms.home },
    { label: t("x.title"), href: routes.cms.x.root },
    { label: record.name },
  ]}
  actions={<EditButton />}
>
  ...
</EntityPage>
```

Geri bağlantısı (`← Liste`) yerine breadcrumb kullanılır. Durum rozetleri, sahip bilgisi `actions` içinde durur.

### Ayar sayfası

```tsx
<div className="space-y-6">
  <PageHeader title={t("settings.x.title")} description={t("settings.x.description")} />
  <Card className="w-full max-w-3xl">...</Card>  {/* tek kolon form ise */}
</div>
```

Ayar sekmeleri, kart ızgarası gibi geniş içerik tam genişlikte kalır.

## Bilinçli istisnalar

Bu ekranlar tam ekran çalışma alanıdır; kabuğun boşluğunu taşır ve kendi araç çubuğunu kullanır. `PageHeader` almaz:

- Gelen kutusu (`/inbox`), Ekip sohbeti (`/team-chat`), İş Yönetimi kanalları (`/work/channels`), Akış düzenleyici (`/workflows/[uuid]`). İş Yönetimi kanalları ekip sohbetiyle aynı deseni kullanır: liste sütununun üstünde küçük `<h1>` ve birincil düğme.
- Akıllı kurulum (`/getting-started`): kenar çubuğu olmayan `(setup)` rota grubunda, kendi `SetupShell` kabuğuyla (adım listesi, marka rengi) tam ekran çalışır. Adım başlıkları kabuğun parçasıdır, `PageHeader` almaz; yüklenirken de aynı kabuk ve iskelet gösterilir (`SmartSetupSkeleton`).
- Kişi profili (`/contacts/[uuid]`): kimlik kartı başlığı içeriğin parçasıdır; sayfa kökü yine tam genişlik ve `gap-4`.
- Yönlendirme ve geri çağrı sayfaları (`/profile/password`, `/profile/preferences`, `/channels/connect/[type]`, `/settings/engineering/callback/[provider]`, `/platform/settings`): ekran çizmez.

TMS (`work` dalı) ekranları bu belgenin kapsamı dışındadır; o dal birleştiğinde aynı kurala göre taşınır.
