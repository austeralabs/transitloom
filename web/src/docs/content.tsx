import type { ReactNode } from 'react'
import type { Lang } from '../i18n'
import { Command, DEPLOY_URL, installCommand } from './Command'
import { REPOSITORY } from './DocsHeader'

const contributing = REPOSITORY + '/blob/main/CONTRIBUTING.md'
const releases = REPOSITORY + '/releases'

export type DocSection = { id: string; title: string; body: ReactNode }

// shortcut: the text is written here twice instead of in a docs tool, while it is one page; move it to Markdown files if it grows into many pages.
export const docs: Record<Lang, DocSection[]> = {
  tr: [
    {
      id: 'getting-started',
      title: 'Başlarken',
      body: (
        <>
          <p>Transitloom, kurumunuzun toplu taşıma verisini hazırlar, denetler ve Google Haritalar, Moovit gibi uygulamalara yayınlar. Yayındaki veri, panelin <strong>Yayınlar</strong> bölümünde listelenen kurum başına sabit GTFS ve GTFS-RT adreslerinden anahtarsız sunulur; bu adresleri uygulamalara siz verirsiniz.</p>
          <p>Transitloom Ubuntu sunucunuzda çalışır. <a href="#install">Kurulum betiğini</a> çalıştırmadan önce <a href={releases}>yayımlanmış bir sürüm</a> olup olmadığını kontrol edin.</p>
        </>
      ),
    },
    {
      id: 'requirements',
      title: 'Gereksinimler',
      body: (
        <ul>
          <li>Ubuntu çalıştıran bir Linux sunucu. Başka dağıtımda betik uyarır, sorun çıkabilir.</li>
          <li>En az 2 GB bellek ve veri diskinde 10 GB boş alan. Daha azında betik uyarır; büyük şehirler için daha fazlası gerekebilir.</li>
          <li>Sunucuya ulaşan 80 ve 443 numaralı portlar. Sertifika ilk ziyarette bu portlar üzerinden alınır.</li>
          <li>Şehrin adresi için bu sunucuyu gösteren bir DNS kaydı, örneğin <code>harita.ornek.com</code>.</li>
          <li>Docker yoksa betik <code>docker.io</code> ve <code>docker-compose-v2</code> paketlerini kurmak için onay ister.</li>
          <li>Sunucunun Geofabrik'e, panel kullanıcılarının tarayıcılarının da OpenFreeMap'e ulaşması gerekir: harita verisi ve altlığı oradan gelir.</li>
        </ul>
      ),
    },
    {
      id: 'install',
      title: 'Kurulum',
      body: (
        <>
          <p>Root olarak çalıştırın:</p>
          <Command>{installCommand()}</Command>
          <p>Betik sunucuyu kontrol eder, varsa alan adınızı sorar ve servisleri başlatır. Alan adı vermezseniz panel IP adresiyle açılır; sonra paneldeki Alan adı ekranından bağlarsınız. Sonunda kurulum sihirbazının bağlantısını yazar.</p>
          <ul>
            <li>Ayarlar ve üretilen şifreler <code>/opt/transitloom/.env</code> dosyasındadır; yalnızca root okuyabilir, gizli tutun.</li>
            <li>Veriler, haritalar ve yayınlar <code>/var/lib/transitloom</code> altındadır.</li>
            <li>Yedek parolası bir kez gösterilir. Sunucu dışında bir yere kaydedin.</li>
          </ul>
          <p>Soru sormadan ya da belirli bir sürümü kurmak için:</p>
          <Command>{`curl -fsSL ${DEPLOY_URL}/install.sh | sudo TRANSITLOOM_VERSION=0.1.0 TRANSITLOOM_HOST=harita.ornek.com bash`}</Command>
        </>
      ),
    },
    {
      id: 'setup-wizard',
      title: 'Kurulum sihirbazı',
      body: (
        <>
          <p>Betiğin yazdığı bağlantıyı tarayıcıda açın. Sihirbaz bitene kadar bağlantıyı saklayın; aynı anahtar <code>.env</code> içinde <code>TRANSITLOOM_SETUP_TOKEN</code> olarak durur.</p>
          <ol>
            <li><strong>Şehir:</strong> ülkeyi seçip şehri arayın. Harita arka planda hazırlanır.</li>
            <li><strong>Hesap:</strong> yönetici e-postanızı ve şifrenizi belirleyin.</li>
            <li><strong>Panel:</strong> harita bitince panel açılır. Kurum ekleyin ve yayınlayın.</li>
          </ol>
          <p>Şehir araması OpenStreetMap'e gider; harita, şehrin bulunduğu en küçük Geofabrik bölgesinden iner, şehrin alanı kesilir ve dosya sonra silinir.</p>
          <p>Sihirbaz bitince kendini kapatır.</p>
        </>
      ),
    },
    {
      id: 'data-panel',
      title: 'Veri paneli',
      body: (
        <>
          <p>Panel <code>/panel.html</code> adresindedir; şehrin adresi de doğrudan panel girişine gider. <strong>Genel bakış</strong> ekranında kuruma göre yayın durumunu, son kontrolü ve taslakları görebilirsiniz. Bir kurumun yeni dosyası reddedildiğinde önceki verisi yayında kalabilir. Bu durumda kurum hem <strong>Sorunlu</strong> hem <strong>Yayında</strong> listesinde görünür. Telefonda menü düğmesiyle bir kurum seçin ve <strong>Veri bölümleri</strong> listesinden ilgili ekranı açın. <strong>Rota önizlemesi</strong>, yayındaki veriyle rota denemenizi sağlar.</p>
          <ul>
            <li><strong>Şehir yöneticisi</strong> bütün verileri görür ve yayınlar. <strong>Kurum editörü</strong> yalnızca kendisine verilen verileri düzeltir.</li>
            <li>Hat, durak, sefer ve takvimi panelden değiştirirsiniz. Düzeltmeler özgün dosyadan ayrı saklanır.</li>
            <li><strong>Kontrol</strong> sekmesinde hataları ve takvim durumunu inceleyin. Önümüzdeki yedi gün içinde geçerli sefer yoksa yayın durur. <strong>Düzeltmeyi önizle</strong> ile kaç seferin ve durak saati kaydının etkileneceğini görün. Düzeltmeyi taslağa kaydettikten sonra <strong>Değişiklikleri kontrol et</strong> ile sonucu doğrulayın.</li>
            <li>Yayın önce değişenleri kontrol eder. Kontrolden geçemeyen veri eski haliyle yayında kalır ve size bildirilir, diğerlerini durdurmaz. Sorun çıkarsa önceki sürüme dönebilirsiniz.</li>
            <li>Panelde yayınlanan düzeltmeler ve otomatik onarımlar, kaynaktan yeni dosya geldiğinde üzerine yeniden uygulanır; yayınlanmamış taslak varken kaynak yenilenmez. Düzeltmeleri geri alırsanız veri olduğu gibi kaynağa döner.</li>
            <li>Beş yanlış şifre, hesabı 15 dakika kilitler. Her değişiklik kimin yaptığıyla birlikte kaydedilir.</li>
          </ul>
        </>
      ),
    },
    {
      id: 'using-the-panel',
      title: 'Paneli kullanmak',
      body: (
        <>
          <p>Hat, sefer, durak ve takvim değişiklikleri önce taslağa kaydedilir. Yolcular bunları yayınlandıktan sonra görür. Yolcu duyuruları ise anında geçerli olur.</p>
          <ul>
            <li>Eksik veya süresi dolan takvimlerde <strong>Takvim kapsamını kontrol et</strong> seçeneğini açın. Kurumun güncel tarifesini alın. Aynı gün ve tarihlerde çalışan takvim kodlarını seçin, günleri, tarihleri ve tarife belgesini girin. Sefer saatleri değiştiyse hatları da güncelleyin. Özel günler korunur. Taslağı kontrol edip yayın için yöneticiye iletin.</li>
            <li><strong>Takvim</strong> ekranında dönemi açıp etkilenen hatları inceleyin. Saatlerin geçerliliğini kurumla doğruladıktan sonra yeni bitiş tarihini girin veya 3, 6 ya da 12 ay ekleyin. Kısayollar, süresi dolmuş dönemlerde bugünü, diğerlerinde mevcut bitiş tarihini esas alır. <strong>Taslağa kaydet</strong> ile onaylayın.</li>
            <li><strong>Özel günler ve tatiller</strong> bölümünde takvim kodunu ve tarihi seçerek o güne sefer ekleyebilir veya o günün seferlerini iptal edebilirsiniz.</li>
            <li><strong>Saatleri değiştirmek:</strong> <strong>Hatlar</strong> sekmesinde hattı seçin, günlerin yanındaki <strong>Değiştir</strong> ile ilk ve son seferi ve sıklığı yazın.</li>
            <li><strong>Seferler</strong> sekmesinde hat adı, yön veya sefer koduyla arama yapın. Tek bir hattı incelemek için <strong>Hatlar</strong> ekranında <strong>Seferleri gör</strong> düğmesini kullanın. <strong>Saat sorunu</strong> filtresiyle ilgili seferi seçin, <strong>Soruna git</strong> ile hatalı durağa geçin ve saatleri düzelttikten sonra kaydedin.</li>
            <li><strong>Yeni hat eklemek:</strong> <strong>Yeni hat ekle</strong> ile adı, durakları, uçtan uca süreyi, günleri ve saatleri girin; seferler sizin yerinize oluşturulur.</li>
            <li><strong>Duraklar</strong> ekranında durağı listeden veya haritadan seçin. Harita, açık sayfada konumu bilinen durakları gösterir. İşareti sürükleyin, haritaya dokunun veya koordinatları girin. Ardından <strong>Taslağa kaydet</strong> düğmesine basın.</li>
            <li>Lisanslı kurulumlarda <strong>Geçmiş</strong> ekranında kurumun son 200 işlemi içinde arama yapabilirsiniz. Bekleyen düzenlemeleri görmek için <strong>Taslakta</strong> filtresini kullanın. Duyuruları ve bağlantı işlemlerini <strong>Canlı veri</strong> filtresinde bulabilirsiniz.</li>
            <li><strong>Yayınlar</strong> ekranında bir kurum seçerek kontrol sonuçlarını açın. Şehir yöneticisi <strong>İlk yayını incele</strong> veya <strong>Değişiklikleri yayınla</strong> ile yolculara etkisini inceleyip yayını onaylayabilir. Yayınlanan kurumların GTFS ve varsa GTFS-RT adreslerini kopyalamak için paneli şehrin alan adından açın.</li>
            <li>Şehir yöneticisi <strong>Ayarlar</strong> ekranından şifresini değiştirebilir, kullanıcı erişimlerini ve güncellemeleri yönetebilir. Kendi sunucunuzda alan adı, HTTPS sertifikası ve lisans işlemlerine de buradan ulaşabilirsiniz.</li>
          </ul>
        </>
      ),
    },
    {
      id: 'realtime-data',
      title: 'Canlı veri',
      body: (
        <>
          <p><strong>Canlı veri</strong> ekranındaki <strong>Filo özeti</strong>, seçili kaynaktan son beş dakikada konumu alınan araçları ve kaçının tarifedeki bir seferle eşleştiğini gösterir. Takip kapalıyken özet, ekran görünür olduğu sürece 30 saniyede bir yenilenir.</p>
          <p><strong>Filoyu göster</strong> ile listeyi ve haritayı açın. Ekran görünürken araçlar ve özet 15 saniyede bir yenilenir. Harici GTFS-RT kaynaklarındaki araçlar bu görünüme dahil edilmez. <strong>Konum zamanı</strong> aracın bildirim saatini, <strong>Panel yenileme saati</strong> ise panelin sunucudan son veri aldığı zamanı gösterir.</p>
          <p>Araç koduyla arayın veya hat ve sefer eşleşmesine göre filtreleyin. Haritada tüm sayfalardaki sonuçlar görünür. Sayılı bir kümeyi seçerek yakınlaşın. Bir aracı listeden veya haritadan seçtiğinizde yakın durağı ve tahmini zaman farkını görebilirsiniz. Kurum API’sinden gelen araçlarda eşleşme dayanağı ve gerekçesi de görünür. <strong>Tümünü göster</strong> ile filtreye uyan araçları yeniden kadraja alın. Dar ekranlarda <strong>Liste</strong> ve <strong>Harita</strong> arasında geçiş yapabilirsiniz. Harita açılamazsa araç listesi kullanılabilir.</p>
          <p><strong>Veri bağlantıları → Kurum araç API’si</strong> bölümüne kurumun HTTPS adresini girin. Kimlik doğrulama yöntemini ve 15, 30 veya 60 saniyelik çekme aralığını seçin. Gerekirse erişim anahtarını ayrı alana yazın. Kayıtlı anahtarı korumak için bu alanı boş bırakın. Adres veya doğrulama yöntemi değişirse yeni anahtar gerekir.</p>
          <p><strong>Bağlantıyı test et</strong> ile ayarları kaydetmeden geçerli ve atlanan araç sayılarını ve eşleşme sonuçlarını kontrol edin. Tarife yayımlanmamışsa araçlar eşleşmeden görünür. <strong>Filo takibinde bu API’yi kullan</strong> seçeneğini işaretleyip <strong>Kaydet ve etkinleştir</strong> düğmesine basın. Panel kapalıyken de sunucu konumları almaya devam eder.</p>
          <p>Kurum API’sinden gelen araçlar dört durumdan birinde görünür: <strong>Eşleşti</strong>, <strong>Belirsiz</strong> (birden fazla sefer uyuyor veya bildirilen bilgi çelişiyor), <strong>Eşleşmedi</strong> (uyan sefer yok) ve <strong>Sefer dışı</strong> (kurum öyle bildirdi). Kurum her araç için sefer kodunu göndermelidir. Kod yoksa sefer yalnızca tarifeden tahmin edilir. Bir sefer aralığı kadar geciken araç, sonraki sefer gibi görünebilir. Bu durumda <strong>Eşleşme dayanağı</strong> alanında <strong>Tarifeden tahmin</strong> yazar.</p>
          <p><strong>Son başarılı çekim</strong> kurumdan en son ne zaman veri alındığını gösterir. Kesintide panel konumları ölçümden itibaren en fazla beş dakika gösterir. Boş liste gelirse araçlar hemen temizlenir. API’yi kapatıp kaydettiğinizde veya bağlantıyı sildiğinizde panel GPS köprüsüne döner. Kurum API’sindeki konumlar yolculara yayımlanmaz. Mevcut yolcu yayınları değişmez.</p>
          <ul>
            <li><strong>Yolcu duyuruları:</strong> gecikme, güzergâh değişikliği veya durdurulan seferler için tüm kuruma, belirli bir hatta ya da durağa duyuru yazın. Duyuru rota motoru yeniden kurulmadan hemen rota sonuçlarında ve kurumun açık GTFS-RT adresinde görünür.</li>
            <li><strong>Araç GPS köprüsü:</strong> hazır GTFS-RT sunucusu olmayan kurumlar, Canlı veri sekmesinde oluşturulan araç anahtarıyla (<code>X-Vehicle-Key</code> başlığı) <code>POST /v1/realtime/&lt;veri-no&gt;/vehicles</code> adresine ham araç konumlarını (<code>id</code>, <code>latitude</code>, <code>longitude</code>, isteğe bağlı <code>line</code>, <code>tripId</code> ve <code>serviceStatus</code>) gönderebilir. Transitloom geçerli konumları GTFS-RT 2.0 <code>VehiclePosition</code> olarak yayımlar. Sefer ve gecikme bilgisi için her konumla birlikte güncel <code>tripId</code> değerini gönderin. Hat aynı gün birden fazla sefer yapıyorsa veya seferler farklı hizmet günlerinde çakışıyorsa sevk kaydındaki <code>startDate</code> (YYYYMMDD) ve planlanan <code>startTime</code> (HH:MM:SS) zorunludur. Aynı saatteki farklı yönler için <code>directionId</code> gönderin. Durak bildiriyorsanız <code>stopId</code>, <code>currentStopSequence</code> ve <code>currentStatus</code> alanlarını kullanın. Kod eksikse veya tarife, saat, konum ya da bildirilen hatla uyuşmuyorsa önceki eşleşme silinir ve <code>TripUpdate</code> yayımlanmaz. Hizmet dışı araçlarda <code>serviceStatus</code> değerini <code>outOfService</code> olarak gönderin. Bu durumda yalnızca konum paylaşılır. Şehir API anahtarı burada geçersizdir. Araç anahtarını yalnızca kurumun cihazlarına verin.</li>
            <li><strong>Dış GTFS-RT adresi:</strong> kurumun kendi GTFS-Realtime adresi varsa girin; adres tarayıcıda açıldığında dosya indirmelidir ve sefer numaraları yayındaki veriyle eşleşmelidir.</li>
          </ul>
        </>
      ),
    },
    {
      id: 'updating',
      title: 'Güncelleme',
      body: (
        <>
          <p>Daha yeni bir sürüme geçmek için kurulum komutunu yeniden çalıştırın. Betik <code>.env</code> dosyasına dokunmaz. Aynı sürüm kuruluysa yalnızca servisleri yeniden başlatır; daha yeni bir sürümde güncelleyiciyi çalıştırır: yeni imajı indirir, imzasını denetler, yedek alır ve sunucuyu yeni imajla başlatır. Yeniden başlarken rotalar kısa süre kesilir.</p>
          <Command>{installCommand()}</Command>
          <p>Yöneticiler güncellemeyi panelin <strong>Güncellemeler</strong> ekranından da yapabilir. Ekran daha yeni sürümleri notlarıyla listeler. <strong>Şimdi güncelle</strong> ya da <strong>Bu gece 02:00'de güncelle</strong> (sunucu saati) seçilebilir; güncelleme başlamadan istek iptal edilebilir. Yeni sürüm doğru başlamazsa önceki sürüm yeniden başlatılır; veritabanı değişmişse güncellemeden önce alınan yedek geri yüklenir. Panelden güncelleme için kurulumun <code>/etc/cron.d</code> altına yazdığı zamanlama gerekir. Bu zamanlaması olmayan sunucular kabukta <code>sudo /opt/transitloom/update.sh &lt;sürüm&gt;</code> komutuyla güncellenir. İnternet erişimi olmayan sunucuda <code>.env</code> dosyasına <code>TRANSITLOOM_UPDATE_CHECK=off</code> yazarak sürüm denetimini kapatın.</p>
        </>
      ),
    },
    {
      id: 'backups',
      title: 'Yedek ve geri yükleme',
      body: (
        <>
          <p>Yedek her gece 03.30'da alınır, şifreli bir dosya olarak <code>/var/lib/transitloom-backups</code> altına yazılır ve kabul edilmeden önce geri okunarak denetlenir. Son 14 yedek saklanır. Elle almak için:</p>
          <Command>cd /opt/transitloom && ./backup.sh</Command>
          <p>Yedekler varsayılan olarak aynı sunucuda kalır, sunucu kaybolursa onlar da kaybolur. <code>.env</code> içinde <code>BACKUP_REMOTE</code> ayarlayarak rsync ile başka bir sunucuya da kopyalayın. Yedek, <code>BACKUP_PASSPHRASE</code> parolası olmadan açılamaz; bu parolanın bir kopyasını sunucu dışında tutun.</p>
          <h3>Yeni sunucuya geri yükleme</h3>
          <p>Önce kurulum betiğini çalıştırmayın: geri yükleme kendi <code>.env</code> dosyasını getirir. Yedek dosyasını sunucuya kopyaladıktan sonra:</p>
          <pre className="sample"><code>{`apt-get install -y docker.io docker-compose-v2
mkdir -p /opt/transitloom && cd /opt/transitloom
curl -fsSLO ${DEPLOY_URL}/compose.yaml
curl -fsSLO ${DEPLOY_URL}/backup.sh
curl -fsSLO ${DEPLOY_URL}/restore.sh
chmod 700 backup.sh restore.sh
./restore.sh transitloom-20261104-033000.tl.enc`}</code></pre>
          <p>Betik önce parolayı ve dosyanın bütünlüğünü denetler, neyin değişeceğini söyleyip onay ister. Motorlar yedekte yoktur; geri yükleme sonunda <code>docker compose exec api transitloom republish-all</code> ile onları çalıştıkları veriden yeniden kurar. Bu bitene kadar rotalar kapalıdır. Veri klasörünün sahipliğini de kapsayıcının kullanıcısına (10001) verir.</p>
        </>
      ),
    },
    {
      id: 'certificates',
      title: 'Sertifika',
      body: (
        <>
          <p>Sertifika Let's Encrypt'ten otomatik alınır ve yenilenir. Kurumunuz kendi sertifikasını kullanmak zorunda değilse bir şey yapmanız gerekmez.</p>
          <h3>Kendi sertifikanız</h3>
          <p>Sertifika zincirini (yaprak sertifika önce) ve şifresiz özel anahtarı <code>DATA_DIR</code> klasörüne (kurulumda <code>/var/lib/transitloom</code>) kopyalayın, sonra kurulum klasöründe çalıştırın:</p>
          <Command>{'cd /opt/transitloom && docker compose exec api transitloom cert-install <şehir> /data/cert.pem /data/key.pem'}</Command>
          <p>Kopyaları işlem bitince silin. Komut panelle aynı denetimleri yapar: anahtar sertifikayla eşleşmeli, sertifikanın süresi dolmamış olmalı, şehrin alan adını kapsamalı ve zincir tam olmalıdır. Yüklenen sertifika bir sonraki bağlantıda, yeniden başlatmadan geçerli olur.</p>
          <p>Yüklenen sertifikayı kimse otomatik yenilemez; süre dolmadan yenisini aynı komutla yükleyin. Panel 30, 14 ve 7 gün kala uyarır. Otomatik sertifikaya dönmek için <code>docker compose exec api transitloom cert-remove &lt;şehir&gt;</code> çalıştırın.</p>
          <h3>Kendi vekil sunucunuz</h3>
          <p>Vekil sunucu sertifikayı tutar ve düz HTTP'yi bu sunucunun 8081 portuna iletir. <code>Host</code> başlığını korumalı ve <code>X-Forwarded-Proto: https</code> göndermeli. 8081 portuna yalnızca vekil sunucu ulaşabilmeli. <code>.env</code> değişince <code>docker compose up -d</code> çalıştırın.</p>
        </>
      ),
    },
    {
      id: 'monitoring',
      title: 'İzleme ve uyarılar',
      body: (
        <>
          <p>Sistem kendini dakikada bir kontrol eder: rota motoru, canlı veri, disk ve son yedek. Şehir yöneticisi durumu ve uyarıları panelde görür. Süresi bitmek üzere olan veri 14 gün önceden bildirilir.</p>
          <ul>
            <li><code>TRANSITLOOM_ALERT_WEBHOOK</code>: uyarıları Slack benzeri bir araca da gönderir.</li>
            <li><code>TRANSITLOOM_HEARTBEAT_URL</code>: her kontrolden sonra çağrılır, sunucu tamamen kapanırsa dışarıdaki servis haber verebilir.</li>
            <li><code>https://adresiniz/healthz</code>: dış çalışma süresi kontrolü için. Veritabanı yanıt vermezse 503 döner.</li>
          </ul>
        </>
      ),
    },
    {
      id: 'license',
      title: 'Lisans',
      body: (
        <>
          <p>Lisanssız kurulumda yayın, canlı veri, gece yenilemesi, panelde düzenleme, rota önizlemesi ve API anahtarlı istekler çalışır. Şunlar lisans gerektirir:</p>
          <ul>
            <li>Birden çok panel kullanıcısı ve editör–yönetici yayın onay akışı. Sihirbaz yalnızca şehrin ilk yöneticisini oluşturur.</li>
            <li>Veri ve hesap geçmişini görmek. Değişiklikler lisanssız da kaydedilir.</li>
            <li>Aynı sunucuda birden çok şehir.</li>
          </ul>
          <p>Size gönderilen lisansı panelin Lisans ekranından ya da komutla yükleyin:</p>
          <Command>{'cd /opt/transitloom && docker compose exec api transitloom license-install "<lisans satırı>"'}</Command>
          <p>Süresi dolan lisans 14 gün daha her şeyi açık tutar, sonra lisanslı özellikler kapanır. Eklenmiş kullanıcılar çalışmaya devam eder.</p>
        </>
      ),
    },
    {
      id: 'api',
      title: 'API',
      body: (
        <>
          <p>İstekler <code>X-Api-Key</code> başlığıyla gönderilir; şehrin adresi tek başına yetmez. Panelin rota önizlemesi anahtar yerine panel oturumunu kullanır. Anahtar, şehir oluşturulurken bir kez gösterilir.</p>
          <ul>
            <li><code>GET /v1/info</code>: şehrin adı, paketindeki ulaşım türleri, veri olan türler, istek sınırı ve haritanın açılış yeri.</li>
            <li><code>GET /v1/places?q=konak</code>: durak, adres ve yer arar, en fazla 8 sonuç. <code>q</code> 2 ile 200 karakter arasında olmalı.</li>
            <li><code>GET /v1/plan</code>: rota bulur.</li>
          </ul>
          <div className="table-wrap"><table>
            <thead><tr><th>Parametre</th><th>Zorunlu</th><th>Örnek</th></tr></thead>
            <tbody>
              <tr><td><code>from</code>, <code>to</code></td><td>Evet</td><td><code>38.4189,27.1287</code> (enlem,boylam)</td></tr>
              <tr><td><code>time</code></td><td>Hayır, varsayılan şimdi</td><td><code>2026-11-03T05:00:00Z</code></td></tr>
              <tr><td><code>modes</code></td><td>Hayır, varsayılan bütün paket</td><td><code>bus,subway</code></td></tr>
            </tbody>
          </table></div>
          <p>Yanıtta <code>itineraries</code> toplu taşımalı, <code>direct</code> yalnızca yürüyüşlü seçenekleri taşır; saatler UTC'dir. <code>realtime</code> doğruysa saatler canlıdır, tarifeli saatler <code>scheduledDeparture</code> ve <code>scheduledArrival</code> alanlarındadır.</p>
          <div className="table-wrap"><table>
            <thead><tr><th>Durum</th><th>Anlamı</th></tr></thead>
            <tbody>
              <tr><td>400</td><td>Geçersiz koordinat ya da bilinmeyen ulaşım türü</td></tr>
              <tr><td>401</td><td>API anahtarı yok ya da geçersiz</td></tr>
              <tr><td>403</td><td>Ulaşım türü pakette yok</td></tr>
              <tr><td>429</td><td>İstek sınırı aşıldı; <code>Retry-After</code> başlığına bakın</td></tr>
              <tr><td>502</td><td>Rota motoru yanıt vermiyor</td></tr>
            </tbody>
          </table></div>
        </>
      ),
    },
    {
      id: 'troubleshooting',
      title: 'Sorun giderme',
      body: (
        <>
          <h3>Kurulum yarıda kaldı</h3>
          <p>Günlüklere bakın, sorunu çözüp komutu yeniden çalıştırın:</p>
          <Command>cd /opt/transitloom && docker compose logs --tail=100</Command>
          <h3>Tarayıcı sertifika hatası veriyor</h3>
          <p>DNS kaydının bu sunucuyu gösterdiğini, 80 ve 443 portlarının dışarıdan ulaşıldığını kontrol edin. Kurumunuzun CAA kaydı Let's Encrypt'i engelliyorsa kendi sertifikanızı kullanın.</p>
          <h3>Sihirbaz “bağlantı geçersiz” diyor</h3>
          <p>Bağlantıdaki anahtar yanlıştır ya da sihirbaz bitmiştir. Doğru anahtar <code>.env</code> içindeki <code>TRANSITLOOM_SETUP_TOKEN</code> değeridir.</p>
          <h3>Canlı saatler görünmüyor</h3>
          <p>Adresten sonra yayın yaptığınızı ve canlı verideki sefer numaralarının yayındaki veriyle eşleştiğini kontrol edin.</p>
        </>
      ),
    },

    {
      id: 'contributing',
      title: 'Katkıda bulunma',
      body: (
        <>
          <p>Bir GTFS kaynağında sorun bulduysanız, GitHub kaydına yeniden üretme adımlarını ve paylaşılabilir küçük bir veri örneği ekleyin. Çeviri ve dokümantasyon katkıları da kabul edilir.</p>
          <h3>Projeyi yerel olarak çalıştırma</h3>
          <p>Depoyu klonlayın ve Go 1.25 veya üstünü, Node.js 22’yi ve Docker’ı kurun. Depo kökünde aşağıdaki komutu çalıştırın. Betik PostgreSQL’i, sunucuyu ve web uygulamasını başlatır, ilk çalıştırmada bir örnek şehir oluşturur.</p>
          <Command>scripts/dev.sh</Command>
          <p>Test komutları ve katkı süreci için <a href={contributing}>katkı rehberine</a> bakın.</p>
        </>
      ),
    },
  ],
  en: [
    {
      id: 'getting-started',
      title: 'Getting started',
      body: (
        <>
          <p>Transitloom prepares and checks your agency’s transit data and publishes it to apps such as Google Maps and Moovit. Published data is served without a key from fixed GTFS and GTFS-RT addresses, one set per agency, listed under <strong>Publications</strong> in the panel; you give these addresses to the apps.</p>
          <p>Transitloom runs on your Ubuntu server. Before running the <a href="#install">installer</a>, check that a <a href={releases}>release</a> is available.</p>
        </>
      ),
    },
    {
      id: 'requirements',
      title: 'Requirements',
      body: (
        <ul>
          <li>A Linux server running Ubuntu. On another distribution the script warns you, and problems may occur.</li>
          <li>At least 2 GB of memory and 10 GB free on the data disk. Below that the script warns you; large cities may need more.</li>
          <li>Ports 80 and 443 reaching the server. The certificate is obtained through them on the first visit.</li>
          <li>A DNS record pointing to this server for the city’s address, such as <code>map.example.com</code>.</li>
          <li>If Docker is missing, the script asks before installing <code>docker.io</code> and <code>docker-compose-v2</code>.</li>
          <li>The server must reach Geofabrik, and panel users’ browsers must reach OpenFreeMap: the map data and base map come from there.</li>
        </ul>
      ),
    },
    {
      id: 'install',
      title: 'Installation',
      body: (
        <>
          <p>Run as root:</p>
          <Command>{installCommand()}</Command>
          <p>The script checks the server, asks for your domain if you have one and starts the services. Without one the panel opens on the IP address; bind a domain later on the panel’s Domain screen. At the end it prints the setup wizard’s link.</p>
          <ul>
            <li>Settings and generated passwords are in <code>/opt/transitloom/.env</code>, readable by root only. Keep it secret.</li>
            <li>Data, maps and releases are under <code>/var/lib/transitloom</code>.</li>
            <li>The backup passphrase is shown once. Save it away from the server.</li>
          </ul>
          <p>To install without questions, or a specific version:</p>
          <Command>{`curl -fsSL ${DEPLOY_URL}/install.sh | sudo TRANSITLOOM_VERSION=0.1.0 TRANSITLOOM_HOST=map.example.com bash`}</Command>
        </>
      ),
    },
    {
      id: 'setup-wizard',
      title: 'Setup wizard',
      body: (
        <>
          <p>Open the link the script printed. Keep it until the wizard is finished; the same token is in <code>.env</code> as <code>TRANSITLOOM_SETUP_TOKEN</code>.</p>
          <ol>
            <li><strong>City:</strong> choose the country and search for the city. The map is prepared in the background.</li>
            <li><strong>Account:</strong> set the administrator’s email and password.</li>
            <li><strong>Panel:</strong> it opens when the map is done. Add agencies and publish.</li>
          </ol>
          <p>The city search goes to OpenStreetMap; the map comes from the smallest Geofabrik region holding the city, its area is cut out and the file removed afterwards.</p>
          <p>The wizard closes itself when finished.</p>
        </>
      ),
    },
    {
      id: 'data-panel',
      title: 'Data panel',
      body: (
        <>
          <p>The panel is at <code>/panel.html</code>; the city’s address leads straight to its sign-in. <strong>Overview</strong> shows each agency’s publication status, latest check and pending drafts. An agency whose latest file failed a check can appear under both <strong>Problems</strong> and <strong>Published now</strong> while its previous version is still live. On a phone, open the menu, pick an agency and use <strong>Data sections</strong> to switch views. <strong>Route preview</strong> lets you try routes on the published data.</p>
          <ul>
            <li>A <strong>city administrator</strong> sees all data and publishes. An <strong>agency editor</strong> corrects only the data they are given.</li>
            <li>You change lines, stops, trips and the calendar in the panel. Corrections are stored apart from the original file.</li>
            <li>Open <strong>Checks</strong> to review errors and the calendar. Publishing requires service in the next seven days. Choose <strong>Preview repair</strong> to see how many trips and stop time records will change. Save the repair to the draft and select <strong>Check the changes</strong> to verify the result.</li>
            <li>Publishing checks what changed first. Data that fails stays as published and is reported, without holding up the rest. If something goes wrong, you can return to the previous version.</li>
            <li>Published corrections and automatic repairs in the panel are re-applied onto new files fetched from the source; while a feed has an unpublished draft, its source refresh waits. Undoing the corrections returns it to the source as it is.</li>
            <li>Five wrong passwords lock an account for 15 minutes. Every change is recorded with who made it.</li>
          </ul>
        </>
      ),
    },
    {
      id: 'using-the-panel',
      title: 'Using the panel',
      body: (
        <>
          <p>Line, trip, stop and calendar changes are saved to the draft. Riders see those changes after publication. Passenger alerts take effect immediately.</p>
          <ul>
            <li>For missing or expiring calendars, open <strong>Check calendar coverage</strong>. Get the current timetable from the agency. Select calendar IDs that share days and dates, enter the period and identify the source document. Update lines if trip times changed. Special dates are preserved. Check the draft and have an administrator publish it.</li>
            <li>Open a period in <strong>Calendar</strong> and check the affected lines. Once the agency confirms the timetable is still valid, enter an end date or add 3, 6 or 12 months. The shortcuts count from today for expired periods and from the current end date for other periods. Select <strong>Save to draft</strong>.</li>
            <li>In <strong>Special days and holidays</strong>, choose a calendar ID and date to add or cancel service for that day.</li>
            <li><strong>Changing times:</strong> choose the line on the <strong>Lines</strong> tab, then use <strong>Change</strong> next to its days to enter the first and last trip and the frequency.</li>
            <li>On the <strong>Trips</strong> tab, search by line, direction or trip code. To limit results to a single line, select <strong>View trips</strong> from <strong>Lines</strong>. Filter by <strong>Time problems</strong>, select a trip and use <strong>Go to problem</strong> to reach the affected stop. Correct the times and save.</li>
            <li><strong>Adding a line:</strong> use <strong>Add a new line</strong> to enter its name, stops, end-to-end time, days and times; the trips are made for you.</li>
            <li>In <strong>Stops</strong>, select a stop from the list or map. The map shows stops with known locations on the current page. Drag the marker, tap the map or enter coordinates, then select <strong>Save to draft</strong>.</li>
            <li>On licensed installations, <strong>History</strong> lets you search the agency’s 200 most recent events. Use <strong>In draft</strong> for pending edits or <strong>Live data</strong> for alerts and connection changes.</li>
            <li>In <strong>Publications</strong>, select an agency to see its checks. The city administrator can select <strong>Review first publication</strong> or <strong>Publish the changes</strong> to review the impact on riders and confirm. Open the panel on the city domain to copy GTFS and available GTFS-RT addresses for published agencies.</li>
            <li>City administrators can change their password and manage users and updates in <strong>Settings</strong>. Self-hosted installations also have domain, HTTPS certificate and license settings.</li>
          </ul>
        </>
      ),
    },
    {
      id: 'realtime-data',
      title: 'Live data',
      body: (
        <>
          <p>In <strong>Live data</strong>, the <strong>Fleet overview</strong> shows how many vehicles reported positions through the selected source in the last five minutes and how many matched scheduled trips. With tracking closed, the overview refreshes every 30 seconds while visible.</p>
          <p>Choose <strong>Show fleet</strong> to open the list and map. Vehicles and totals refresh every 15 seconds while visible. Vehicles from external GTFS-RT sources are excluded. <strong>Position time</strong> is the time of the vehicle report. <strong>Panel refreshed at</strong> shows when the panel last received data from the server.</p>
          <p>Search by vehicle ID or filter by line and trip match. The map includes every page of results. Select a numbered cluster to zoom in. Select a vehicle in either view to see its nearby stop and estimated schedule deviation. Agency API vehicles also show the basis and reason for their trip match. Choose <strong>Show all</strong> to fit the filtered results. On smaller screens, switch between <strong>List</strong> and <strong>Map</strong>. If the map cannot load, the list remains available.</p>
          <p>Open <strong>Data connections → Agency vehicle API</strong> and enter the agency’s HTTPS address. Choose authentication and a polling interval of 15, 30 or 60 seconds. Enter the access key separately if required. Leave it blank to keep a saved key. A new address or authentication method requires a new key for authenticated access.</p>
          <p>Choose <strong>Test connection</strong> to check usable and skipped vehicle counts and trip matches without saving. Vehicles appear without matches until a schedule is published. Select <strong>Use this API for fleet tracking</strong> and choose <strong>Save and enable</strong>. The server continues polling even when the panel is closed.</p>
          <p>Vehicles from the agency API have one of four statuses: <strong>Matched</strong>, <strong>Uncertain</strong> (several trips fit, or the reported details conflict), <strong>Unmatched</strong> (no trip fits) and <strong>Off duty</strong> (as reported by the agency). The agency should send a trip ID for every vehicle. Without one, the trip is only estimated from the schedule. A bus running a whole headway late can look like the next departure. <strong>Match basis</strong> then says <strong>Estimated from the schedule</strong>.</p>
          <p><strong>Last successful fetch</strong> shows when the server last received data from the agency. During an outage, the panel keeps positions for up to five minutes after measurement. An empty list clears the fleet immediately. Disable and save or delete the connection to return to the GPS bridge. The agency API is private to the panel. Passenger feeds stay unchanged.</p>
          <ul>
            <li><strong>Passenger alerts:</strong> post an immediate notice for delays, detours or suspended service on the whole agency, a line or a stop. Riders see it right away in route results and on the agency’s public GTFS-RT address without rebuilding the routing engine.</li>
            <li><strong>Vehicle GPS bridge:</strong> agencies without a GTFS-RT server can send raw vehicle positions (<code>id</code>, <code>latitude</code>, <code>longitude</code>, optional <code>line</code>, <code>tripId</code> and <code>serviceStatus</code>) to <code>POST /v1/realtime/&lt;feed-id&gt;/vehicles</code> with the vehicle key created on the Live data tab, in the <code>X-Vehicle-Key</code> header. Transitloom publishes valid positions as GTFS-RT 2.0 <code>VehiclePosition</code> entities. For trip and delay information, include the current <code>tripId</code> with each position. If a route runs more than once that day or overlaps a trip from an adjacent service day, include <code>startDate</code> (YYYYMMDD) and scheduled <code>startTime</code> (HH:MM:SS) from dispatch. Send <code>directionId</code> to distinguish directions at the same time. To report a stop, include <code>stopId</code>, <code>currentStopSequence</code> and <code>currentStatus</code>. A missing ID or a conflict with the schedule, time, location or reported line clears the previous trip and suppresses the <code>TripUpdate</code>. For off-duty vehicles, set <code>serviceStatus</code> to <code>outOfService</code> to share positions only. The city’s API key cannot write positions. Give the vehicle key only to the agency’s devices.</li>
            <li><strong>External GTFS-RT address:</strong> if the agency already runs a GTFS-Realtime feed, enter its URL; opened in a browser it should download a file, and its trip IDs must match the published data.</li>
          </ul>
        </>
      ),
    },
    {
      id: 'updating',
      title: 'Updating',
      body: (
        <>
          <p>Run the install command again to move to a newer release. The script leaves <code>.env</code> as it is. On the same release it only restarts the services. For a newer one it runs the updater: it downloads the new image, checks its signature, takes a backup and restarts the server on it. Route planning stops for a few minutes while it restarts.</p>
          <Command>{installCommand()}</Command>
          <p>Administrators can also update from the panel's <strong>Updates</strong> screen, which lists newer releases with their notes. Choose <strong>Update now</strong> or <strong>Update tonight at 02:00</strong> (server time). The request can be cancelled until the update starts. If the new version does not start, the previous one starts again; if the database had already changed, the backup taken before the update is restored. Panel updates need the cron schedule that the installer writes to <code>/etc/cron.d</code>. A server without it is updated from the shell with <code>sudo /opt/transitloom/update.sh 0.2.0</code>. On a server without internet access, set <code>TRANSITLOOM_UPDATE_CHECK=off</code> in <code>.env</code>.</p>
        </>
      ),
    },
    {
      id: 'backups',
      title: 'Backup and restore',
      body: (
        <>
          <p>A backup runs every night at 03:30, is written as an encrypted file under <code>/var/lib/transitloom-backups</code>, and is read back to check it before it is accepted. The newest 14 are kept. To run one by hand:</p>
          <Command>cd /opt/transitloom && ./backup.sh</Command>
          <p>By default backups stay on the same server and are lost with it. Set <code>BACKUP_REMOTE</code> in <code>.env</code> to copy them to another server with rsync too. A backup cannot be opened without the <code>BACKUP_PASSPHRASE</code> passphrase; keep a copy of it away from the server.</p>
          <h3>Restoring on a new server</h3>
          <p>Do not run the installer first: the restore brings its own <code>.env</code>. After copying the backup file to the server:</p>
          <pre className="sample"><code>{`apt-get install -y docker.io docker-compose-v2
mkdir -p /opt/transitloom && cd /opt/transitloom
curl -fsSLO ${DEPLOY_URL}/compose.yaml
curl -fsSLO ${DEPLOY_URL}/backup.sh
curl -fsSLO ${DEPLOY_URL}/restore.sh
chmod 700 backup.sh restore.sh
./restore.sh transitloom-20261104-033000.tl.enc`}</code></pre>
          <p>The script first checks the passphrase and that the file is complete, then says what will change and asks you to confirm. Engines are not in the backup; at the end the script rebuilds them from the data they were running, with <code>docker compose exec api transitloom republish-all</code>, and routes are down until that finishes. It also gives the data folder back to the container’s user (uid 10001).</p>
        </>
      ),
    },
    {
      id: 'certificates',
      title: 'Certificates',
      body: (
        <>
          <p>The certificate is obtained from Let’s Encrypt and renewed automatically. Unless your agency must use its own, there is nothing to do.</p>
          <h3>Your own certificate</h3>
          <p>Copy the certificate chain (leaf first) and the unencrypted private key into <code>DATA_DIR</code> (<code>/var/lib/transitloom</code> on the host), then run this in <code>/opt/transitloom</code>:</p>
          <Command>{'cd /opt/transitloom && docker compose exec api transitloom cert-install <city> /data/cert.pem /data/key.pem'}</Command>
          <p>Delete the two copies afterwards. The command runs the same checks as the panel: the key must match the certificate, the certificate must not have expired, it must cover the city’s domain, and the chain must be complete. It takes effect on the next connection, without a restart.</p>
          <p>Nothing renews an uploaded certificate; upload a new one with the same command before it expires. The panel warns at 30, 14 and 7 days. To go back to automatic certificates, run <code>docker compose exec api transitloom cert-remove &lt;city&gt;</code>.</p>
          <h3>Your own proxy</h3>
          <p>The proxy holds the certificate and forwards plain HTTP to port 8081 on this server. It must keep the <code>Host</code> header and send <code>X-Forwarded-Proto: https</code>. Only the proxy may reach port 8081. After changing <code>.env</code>, run <code>docker compose up -d</code>.</p>
        </>
      ),
    },
    {
      id: 'monitoring',
      title: 'Monitoring and alerts',
      body: (
        <>
          <p>The system checks itself every minute: the routing engine, live data, the disk and the last backup. The city administrator sees the state and alerts in the panel. Data about to expire is reported 14 days ahead.</p>
          <ul>
            <li><code>TRANSITLOOM_ALERT_WEBHOOK</code>: also sends alerts to a tool like Slack.</li>
            <li><code>TRANSITLOOM_HEARTBEAT_URL</code>: called after each check, so an outside service can tell you when the whole server is gone.</li>
            <li><code>https://your-address/healthz</code>: for an outside uptime check. It answers 503 when the database does not respond.</li>
          </ul>
        </>
      ),
    },
    {
      id: 'license',
      title: 'License',
      body: (
        <>
          <p>Without a license, publishing, live data, the nightly refresh, editing in the panel, the route preview and requests with an API key all work. These need a license:</p>
          <ul>
            <li>More than one panel user, and the editor-to-admin publish approval workflow. The wizard creates only the city’s first admin.</li>
            <li>Seeing the data and account history. Changes are recorded without a license too.</li>
            <li>More than one city on the same server.</li>
          </ul>
          <p>Install the license you were sent on the panel’s License screen, or with a command:</p>
          <Command>{'cd /opt/transitloom && docker compose exec api transitloom license-install "<license line>"'}</Command>
          <p>An expired license keeps everything open for 14 more days, then the licensed features close. Users already added keep working.</p>
        </>
      ),
    },
    {
      id: 'api',
      title: 'API',
      body: (
        <>
          <p>Requests carry the <code>X-Api-Key</code> header; the city’s address alone is not enough. The panel’s route preview uses the panel session instead of a key. The key is shown once, when the city is created.</p>
          <ul>
            <li><code>GET /v1/info</code>: the city’s name, the modes in its package, the modes with data, its request limit and where its map opens.</li>
            <li><code>GET /v1/places?q=konak</code>: searches stops, addresses and places, at most 8 results. <code>q</code> must be 2 to 200 characters.</li>
            <li><code>GET /v1/plan</code>: finds routes.</li>
          </ul>
          <div className="table-wrap"><table>
            <thead><tr><th>Parameter</th><th>Required</th><th>Example</th></tr></thead>
            <tbody>
              <tr><td><code>from</code>, <code>to</code></td><td>Yes</td><td><code>38.4189,27.1287</code> (latitude,longitude)</td></tr>
              <tr><td><code>time</code></td><td>No, defaults to now</td><td><code>2026-11-03T05:00:00Z</code></td></tr>
              <tr><td><code>modes</code></td><td>No, defaults to the whole package</td><td><code>bus,subway</code></td></tr>
            </tbody>
          </table></div>
          <p>In the response, <code>itineraries</code> use transit and <code>direct</code> are walking only; times are UTC. When <code>realtime</code> is true the times are live, and the timetable’s are in <code>scheduledDeparture</code> and <code>scheduledArrival</code>.</p>
          <div className="table-wrap"><table>
            <thead><tr><th>Status</th><th>Meaning</th></tr></thead>
            <tbody>
              <tr><td>400</td><td>Invalid coordinates or unknown mode</td></tr>
              <tr><td>401</td><td>Missing or invalid API key</td></tr>
              <tr><td>403</td><td>Mode is not in the package</td></tr>
              <tr><td>429</td><td>Over the request limit; see the <code>Retry-After</code> header</td></tr>
              <tr><td>502</td><td>The routing engine is not responding</td></tr>
            </tbody>
          </table></div>
        </>
      ),
    },
    {
      id: 'troubleshooting',
      title: 'Troubleshooting',
      body: (
        <>
          <h3>The install stopped halfway</h3>
          <p>Read the logs, fix the problem and run the command again:</p>
          <Command>cd /opt/transitloom && docker compose logs --tail=100</Command>
          <h3>The browser shows a certificate error</h3>
          <p>Check that the DNS record points to this server and that ports 80 and 443 are reachable from outside. If your agency’s CAA record blocks Let’s Encrypt, use your own certificate.</p>
          <h3>The wizard says the link is invalid</h3>
          <p>The token in the link is wrong, or the wizard has finished. The right token is <code>TRANSITLOOM_SETUP_TOKEN</code> in <code>.env</code>.</p>
          <h3>Live times do not appear</h3>
          <p>Check that you published after setting the address, and that trip numbers in the live data match the published data.</p>
        </>
      ),
    },

    {
      id: 'contributing',
      title: 'Contributing',
      body: (
        <>
          <p>When a GTFS feed exposes a problem, include the steps to reproduce it and a small, shareable data sample in the GitHub issue. Translation and documentation contributions are also welcome.</p>
          <h3>Run the project locally</h3>
          <p>Clone the repository and install Go 1.25 or newer, Node.js 22 and Docker. Run the command below from the repository root. It starts PostgreSQL, the server and the web app, and creates a demo city on the first run.</p>
          <Command>scripts/dev.sh</Command>
          <p>See the <a href={contributing}>contribution guide</a> for test commands and the contribution workflow.</p>
        </>
      ),
    },
  ],
}
