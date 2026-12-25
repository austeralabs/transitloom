import type { ReactNode } from 'react'
import type { Lang } from '../i18n'

export type ReportText = {
  /** Title and description also go into the page's head as they are, so they hold no quotation marks or markup. */
  title: string
  description: string
  /** One or two sentences for the list of reports. */
  result: string
  publisher: string
  short: ReactNode
  body: ReactNode
}
/** `checked` is the day of the check, as year-month-day. */
export type Report = { id: string; checked: string; text: Record<Lang, ReportText> }

const table = (head: ReactNode[], rows: ReactNode[][]) => (
  <div className="table-wrap">
    <table>
      <thead><tr>{head.map((cell, n) => <th key={n} scope="col">{cell}</th>)}</tr></thead>
      <tbody>{rows.map((row, n) => <tr key={n}>{row.map((cell, m) => (m ? <td key={m}>{cell}</td> : <th key={m} scope="row">{cell}</th>))}</tr>)}</tbody>
    </table>
  </div>
)

const section = (title: string, body: ReactNode) => <section className="docs-section"><h2>{title}</h2>{body}</section>
const appendix = (title: string, body: ReactNode) => <details className="report-appendix"><summary>{title}</summary><div className="docs-section">{body}</div></details>
const ja = (text: string) => <span lang="ja">{text}</span>
const code = (text: string) => <code>{text}</code>
const link = (href: string, text: string) => <a href={href}>{text}</a>

const IETT_PAGE = 'https://data.ibb.gov.tr/dataset/iett-gtfs-verisi'
const TRANSPORT_PAGE = 'https://data.ibb.gov.tr/dataset/public-transport-gtfs-data'
const IBB_LICENSE = 'https://data.ibb.gov.tr/license'
const TOEI_BUS_PAGE = 'https://ckan.odpt.org/dataset/b_bus_gtfs_jp-toei'
const TOEI_TRAIN_PAGE = 'https://ckan.odpt.org/dataset/train-toei'
const CC_BY = link('https://creativecommons.org/licenses/by/4.0/', 'CC BY 4.0')

const iettFiles = [
  ['agency.csv', 'c98f1b507ab5978f4b2c256ef479ccdd777dc504c7dd06aab5ba2a730599be22'],
  ['calendar.csv', '16126b2194aa7345af8bdd370ac9605ba20863f5d50fe4bacd0dd27e98ecfe0c'],
  ['routes.csv', '830aa6fec981a699d8164bd5569a1c90e7154b95f713be3fc1327a9ac71cbc3a'],
  ['stops.csv', 'fe68b255378db380aee114ab8f93002c7a23aaf32850c5cd35db419d611382bc'],
  ['trips.csv', '770bb89b6de173a86bfd7ed4619cfdf2dd1a8ddf81b2179f0e9c45b785ca7b7c'],
  ['stop_times.csv', 'c6385b15b65ffb60f5b03713c429b9ad8a4ad99ce67aa9a9791e06283a3e5acb'],
  ['stop_times.zip', 'e9ad7f8338c9778b65c3f61a6a4977a2cb9dd5a5c91e8536b36e10ea8188a75a'],
]
const transportFiles = [
  ['agency.csv', '651f34391e06b8a2ae6d69caa868a6b95b9364061e7ab53e55d30fa900e73656'],
  ['calendar.csv', '97ec0e730189551053b4fbcddac2b801a9bcf76dc94cae6ad586feb7c1ec2d4f'],
  ['frequencies.csv', '7f2778f7bcc6d318d0cbb5e5dd8679c969d7fecdc808e921e514dea6044f800d'],
  ['routes.csv', '552adddb25d53bc1484b9c612f620c417cf2ed6dfc4da2387fa6fe8b5a655400'],
  ['shapes.csv', '30c7b28e8074d5a053eb517b46f24bed0dbd58ad50bd0f376ae0719c1f9b297d'],
  ['stop_times.csv', 'dad8249b6179e367ea40cab25bb5045187ddb6edd31cd9a273bbf2cf2b637500'],
  ['stops.csv', '7f1f32a945fc03b8d792fe4aee19fc478ff7aee6b8338c123e7ef97cd6aee40c'],
  ['trips.csv', '34e059c18f52ec4a413cbf6da37cf1d6bde9982efdcee0987ca32e2f4915b517'],
]
const toeiFiles: [bus: string, trains: string] = ['f026b30456edd8c4f3fa10fc6971499b0f113b588de5298145d6fed7389a70b0', '6f1287ad797be66718ee5f24948bfc473bbb35d7a2ffcd1488ac5fe070a8f4f3']

const fingerprints = (set: string, files: string[][]) => files.map(([file, sha256]) => [<>{set}<br /><code>{file}</code></>, code(sha256)])

// shortcut: the text is written here twice, like the docs; split it into one file per report when there are more than a few.
export const reports: Report[] = [
  {
    id: 'istanbul',
    checked: '2026-12-25',
    text: {
      en: {
        title: 'Istanbul: the open transit data of İBB',
        description: 'A check of the timetable data that İBB publishes openly: what is in it, what affects riders, what only the publisher can fix and what is already good.',
        result: 'İBB publishes İETT’s bus timetable under an open licence. In their present form, the tables cannot be loaded directly into a GTFS tool.',
        publisher: 'İETT and the İBB Department of Information Technologies',
        short: (
          <ul>
            <li><strong>İBB publishes İETT’s bus timetable under an open licence.</strong> All 135,625 trips in the tables have a line, stops, and start and end times.</li>
            <li><strong>In their present form, the tables cannot be loaded directly into a GTFS tool.</strong> The portal describes this set as “the files necessary to create GTFS data”, not as a finished GTFS file.</li>
            <li><strong>The dates matter.</strong> İETT’s timetable ends on 31 December 2026. In the second set, with the metro, Marmaray, ferries and minibuses, the dates of all trips have passed; İBB says clearly on its page that this set is no longer updated.</li>
          </ul>
        ),
        body: (
          <>
            {section('What is in the data', <>
              {table(['', 'İETT GTFS data', 'Public transport GTFS data'], [
                ['Covers', 'İETT buses', 'Metro İstanbul, Marmaray, Şehir Hatları, İDO, Turyol, Dentur Avrasya, minibuses, shared taxis'],
                ['Format', <>6 separate CSV tables and one <code>stop_times.zip</code></>, '8 separate CSV tables'],
                ['Line records', '9,274 (1,095 different line codes)', '499'],
                ['Stops', '15,390', '7,073'],
                ['Trips', '135,625', '14,389'],
                ['Service dates', '16 March 2026 – 31 December 2026', 'All end on or before 31 December 2024'],
                ['File dates', <>17 March 2026 (<code>agency</code> 13 March 2024)</>, 'Between 1 March 2023 and 13 March 2024'],
              ])}
              <p>İETT writes each route variant as its own line, so there are far more line records than line codes. We found no live data in GTFS-RT format on the portal. İETT has separate web services, which we did not test.</p>
            </>)}
            {section('Result for the data as published', <>
              <p>We did not touch the content of the tables. We only renamed them to <code>.txt</code> and put them in a zip. For <code>stop_times</code> we used the portal’s ZIP file.</p>
              {table(['', 'İETT', 'Public transport'], [
                ['Could a GTFS tool read it?', 'No, most tables could not be read', 'No, most tables could not be read'],
                ['Errors', '61', '148,115'],
                ['Main cause', '4 tables separate columns with semicolons instead of commas (16 errors)', '5 tables are saved in an older Turkish character encoding instead of UTF-8 (147,859 errors)'],
              ])}
              <p>The high number in the second set does not mean 147,859 separate problems. It is one save setting, counted again in every cell with a Turkish letter.</p>
            </>)}
            {section('What affects riders', <>
              <ol>
                <li><strong>The dates.</strong> İETT trips end on 31 December 2026, six days after the check. The second set has no trips for the check day, so a metro or ferry search with this data finds nothing. Its page says that this data will not be updated.</li>
                <li><strong>Stop positions.</strong> None of İETT’s 15,390 stops has coordinates that can be read directly. For example, one latitude is written <code>410.191.700.005.564</code>; it is most likely 41.0191700005564. In four stops the damage goes further: three have rounded numbers such as <code>4,12E+14</code>, and one has a date and time mixed into the latitude. The exact position of the three rounded stops cannot be recovered from the file.</li>
                <li><strong>The CSV version of <code>stop_times</code> is incomplete.</strong> It has exactly 1,048,576 lines, the row limit of spreadsheet programs such as Excel. It holds only 18,934 of the 135,625 trips. Its 338 times after midnight are empty as well. <strong>The ZIP file on the same page has all 135,625 trips</strong>, and users should prefer it.</li>
                <li><strong>Damaged letters in line names.</strong> 9,067 of 9,279 line rows have a garbled name, for example <code>KADIKÃ–Y - KÄ°RAZLITEPE</code> for KADIKÖY - KİRAZLITEPE. The stop names are fine.</li>
                <li><strong>Unclear stop order in 45 trips.</strong> On lines 10EK (31 trips) and 8A (14 trips), two stops share one position number. For example, on 10EK both ÜLKER SPOR VE ETKİNLİK SALONU and ATAŞEHİR EMNİYET are number 6.</li>
              </ol>
              <p>Points 2, 3 and 4 fit files that were opened and saved again in a spreadsheet program. We cannot confirm this from outside.</p>
            </>)}
            {section('Warnings that do not matter', <>
              <p>These counts come from the İETT test copy in the appendix. The published tables could not be read, so the tool did not reach these checks there.</p>
              <ul>
                <li><strong>87,547 warnings</strong> are about names in capital letters. This is only a matter of style.</li>
                <li><strong>3,876 warnings</strong> are about repeated line codes and names. They come from writing each route variant as its own line.</li>
                <li><strong>1,350 stops</strong> are not used by any trip. Extra stops in the list do not mislead riders.</li>
              </ul>
            </>)}
            {section('What only the publisher can fix', (
              <ol>
                <li>Publish the 2027 İETT timetable before 31 December.</li>
                <li>Publish a current data set for the metro, Marmaray, ferries and minibuses.</li>
                <li>Export the tables from the source system in UTF-8 with commas, without a spreadsheet program in between.</li>
                <li>Put the tables together in one GTFS zip file.</li>
                <li>Correct the position numbers on 10EK and 8A.</li>
              </ol>
            ))}
            {section('What is already good', (
              <ul>
                <li>An open licence, direct download without registration, and an orderly data page.</li>
                <li>The portal says clearly that the second set will not be updated, and gives the last update date of each operator’s data.</li>
                <li>In the İETT data, every trip belongs to a known line, and every stop time to a known stop.</li>
                <li>In the İETT data, every trip has a time at its first and last stop.</li>
                <li>Turkish letters are correct in the İETT stop names.</li>
              </ul>
            ))}
            {section('Coverage', (
              <ul>
                <li><strong>Checked:</strong> the two data sets above.</li>
                <li><strong>Not checked:</strong> the web services of İETT, Metro İstanbul and other bodies. Because the dates of the second set have passed, this report does not describe today’s metro, Marmaray, ferry or minibus service.</li>
              </ul>
            ))}
            {section('Source and licence', (
              <ul>
                <li><a href={IETT_PAGE}>IETT GTFS Data</a>, publisher İETT, page updated 21 April 2026.</li>
                <li><a href={TRANSPORT_PAGE}>Public Transport GTFS Data</a>, publisher İBB Department of Information Technologies, page updated 12 March 2025.</li>
                <li>Licence: <a href={IBB_LICENSE}>Istanbul Metropolitan Municipality Open Data License</a>. Contains public sector information licensed under the Attribution 4.0 International (CC BY 4.0).</li>
              </ul>
            ))}
            {section('About this check', <>
              <p>Transitloom ran this check on public data. İBB, İETT and the other bodies named here are not customers of Transitloom and did not take part. Error and warning counts come from the MobilityData GTFS validator 8.0.1. Row and trip counts and the examples are our own count from the files.</p>
              <p>A technical check does not prove that the timetable matches the street. We did not test how Google or Moovit read this data.</p>
            </>)}
            {appendix('Appendix: the test copy we changed', <>
              <p><strong>This section is about a copy that we changed, not about İBB’s files.</strong> We wanted to see what remains once the format is solved. We did not publish the copy.</p>
              {table(['', 'İETT copy', 'Public transport copy'], [
                ['Errors left', '45 (the 45 trips above)', '482'],
                ['Did the tool read the tables?', 'Yes', 'Yes'],
              ])}
              <h3>Changes we made in the İETT copy</h3>
              <ul>
                <li>Changed the separator from semicolon to comma in 4 tables.</li>
                <li>Put the decimal point after the first two digits for 15,386 stops.</li>
                <li>Removed the date and time mixed into the latitude of 1 stop.</li>
                <li>Put shifted columns back for 3 stops and used their rounded coordinates. These three positions may be wrong by kilometres.</li>
                <li>Restored the Turkish letters in 9,067 line names, 522 line codes and 1,755 descriptions.</li>
                <li>Put shifted columns back in 13 line rows, and left out 5 rows without an id.</li>
                <li>Removed the empty, unnamed last column of the <code>stops</code> table.</li>
              </ul>
              <h3>Changes we made in the public transport copy</h3>
              <ul>
                <li>Converted 5 tables from Windows-1254 to UTF-8.</li>
                <li>Opened 3 rows that were wrapped in quotation marks as a whole.</li>
                <li>Encoded the Turkish letters in 5 web addresses.</li>
              </ul>
              <p>Of the 482 errors left in the second set, 234 concern stop order, times and distances, 184 the distances along drawn routes, and 64 service periods whose end looks earlier than their start (for example 23:50 – 01:00). They do not affect riders today, because the dates of this set have passed.</p>
            </>)}
            {appendix('Appendix: file fingerprints (SHA-256)', table(['File', 'Fingerprint'], [...fingerprints('İETT', iettFiles), ...fingerprints('Public transport', transportFiles)]))}
          </>
        ),
      },
      tr: {
        title: 'İstanbul: İBB’nin açık toplu taşıma verisi',
        description: 'İBB’nin açık yayımladığı tarife verisinin kontrolü: içinde ne var, yolcuyu ne etkiliyor, neyi yalnızca yayımcı düzeltebilir ve şimdiden neler iyi.',
        result: 'İBB, İETT otobüs tarifesini açık lisansla yayımlıyor. Tablolar bugünkü biçimiyle bir GTFS aracına doğrudan yüklenemiyor.',
        publisher: 'İETT ve İBB Bilgi İşlem Dairesi Başkanlığı',
        short: (
          <ul>
            <li><strong>İBB, İETT otobüs tarifesini açık lisansla yayımlıyor.</strong> Tablolardaki 135.625 seferin hepsinin hattı, durakları ve kalkış ile varış saatleri var.</li>
            <li><strong>Tablolar bugünkü biçimiyle bir GTFS aracına doğrudan yüklenemiyor.</strong> Portal da bu seti GTFS verisi oluşturmak için gerekli dosyalar olarak tanıtıyor; hazır bir GTFS dosyası olduğunu söylemiyor.</li>
            <li><strong>Tarihler önemli.</strong> İETT’nin tarifesi 31 Aralık 2026’da bitiyor. Metro, Marmaray, vapur ve minibüsleri içeren ikinci setteki bütün seferlerin tarihi ise geçmiş; İBB, bu setin artık güncellenmediğini kendi sayfasında açıkça yazıyor.</li>
          </ul>
        ),
        body: (
          <>
            {section('Veride ne var', <>
              {table(['', 'İETT GTFS verisi', 'Toplu ulaşım GTFS verisi'], [
                ['Kapsam', 'İETT otobüsleri', 'Metro İstanbul, Marmaray, Şehir Hatları, İDO, Turyol, Dentur Avrasya, minibüs, taksi dolmuş'],
                ['Biçim', <>6 ayrı CSV tablosu ve bir <code>stop_times.zip</code></>, '8 ayrı CSV tablosu'],
                ['Hat kaydı', '9.274 (1.095 farklı hat kodu)', '499'],
                ['Durak', '15.390', '7.073'],
                ['Sefer', '135.625', '14.389'],
                ['Hizmet tarihleri', '16 Mart 2026 – 31 Aralık 2026', 'Hepsi 31 Aralık 2024’te veya daha önce bitiyor'],
                ['Dosya tarihleri', <>17 Mart 2026 (<code>agency</code> 13 Mart 2024)</>, '1 Mart 2023 ile 13 Mart 2024 arası'],
              ])}
              <p>İETT her güzergâhı ayrı bir hat olarak yazdığı için hat kaydı sayısı hat kodu sayısından çok yüksek. Portalda GTFS-RT biçiminde canlı veri bulamadık. İETT’nin ayrı web servisleri var; bunları denemedik.</p>
            </>)}
            {section('Yayımlandığı hâliyle sonuç', <>
              <p>Tabloların içeriğine dokunmadık. Yalnızca adlarını <code>.txt</code> yaptık ve zip içine koyduk; <code>stop_times</code> için portaldaki ZIP dosyasını kullandık.</p>
              {table(['', 'İETT', 'Toplu ulaşım'], [
                ['GTFS aracı okuyabildi mi?', 'Hayır, tabloların çoğu okunamadı', 'Hayır, tabloların çoğu okunamadı'],
                ['Hata', '61', '148.115'],
                ['Asıl neden', '4 tabloda sütunlar virgül yerine noktalı virgülle ayrılmış (16 hata)', '5 tablo UTF-8 yerine eski bir Türkçe karakter kodlamasıyla kaydedilmiş (147.859 hata)'],
              ])}
              <p>İkinci setteki yüksek sayı 147.859 ayrı sorun demek değil. Tek bir kayıt ayarı, içinde Türkçe harf olan her hücrede yeniden sayılıyor.</p>
            </>)}
            {section('Yolcuyu etkileyen bulgular', <>
              <ol>
                <li><strong>Tarihler.</strong> İETT seferleri kontrolden altı gün sonra, 31 Aralık 2026’da bitiyor. İkinci sette kontrol günü için hiç sefer yok; bu veriyle metro veya vapur araması sonuç vermez. Setin sayfasında bu verinin güncellenmeyeceği yazıyor.</li>
                <li><strong>Durak konumları.</strong> İETT’nin 15.390 durağının hiçbirinde koordinat doğrudan okunamıyor. Örneğin enlem <code>410.191.700.005.564</code> yazıyor; doğrusu büyük olasılıkla 41,0191700005564. Dört durakta bozulma daha derin: üçünde sayı <code>4,12E+14</code> gibi yuvarlanmış, birinde enleme tarih ve saat karışmış. Yuvarlanan üç durağın tam yeri dosyadan geri getirilemez.</li>
                <li><strong>CSV biçimindeki <code>stop_times</code> eksik.</strong> Dosya tam 1.048.576 satır; bu, Excel gibi tablo programlarının satır sınırıdır. İçinde 135.625 seferin yalnızca 18.934’ü var. Gece yarısından sonraki 338 saat de boş. <strong>Aynı sayfadaki ZIP dosyasında 135.625 seferin hepsi var</strong>; kullanıcılar onu tercih etmeli.</li>
                <li><strong>Hat adlarında bozuk harfler.</strong> 9.279 hat satırının 9.067’sinde ad bozuk görünüyor; örneğin <code>KADIKÃ–Y - KÄ°RAZLITEPE</code>, yani KADIKÖY - KİRAZLITEPE. Durak adları ise düzgün.</li>
                <li><strong>45 seferde durak sırası belirsiz.</strong> 10EK (31 sefer) ve 8A (14 sefer) hatlarında iki durak aynı sıra numarasını taşıyor. Örneğin 10EK’da ÜLKER SPOR VE ETKİNLİK SALONU ile ATAŞEHİR EMNİYET’in ikisi de 6. sırada.</li>
              </ol>
              <p>2, 3 ve 4. maddeler, dosyaların bir tablo programında açılıp yeniden kaydedilmesiyle uyumlu. Bunu dışarıdan doğrulayamayız.</p>
            </>)}
            {section('Önemsiz uyarılar', <>
              <p>Bu sayılar ekteki İETT deneme kopyasından geliyor. Yayımlanan tablolar okunamadığı için araç orada bu kontrollere geçemedi.</p>
              <ul>
                <li><strong>87.547 uyarı</strong> adların büyük harfle yazılmasıyla ilgili. Yalnızca görünüş meselesi.</li>
                <li><strong>3.876 uyarı</strong> aynı hat kodu ve adının tekrar etmesiyle ilgili. İETT’nin her güzergâhı ayrı yazmasından kaynaklanıyor.</li>
                <li><strong>1.350 durak</strong> hiçbir seferde kullanılmıyor. Listede fazladan durak olması yolcuyu yanıltmaz.</li>
              </ul>
            </>)}
            {section('Yalnızca yayımcının düzeltebileceği işler', (
              <ol>
                <li>2027 İETT tarifesini 31 Aralık’tan önce yayımlamak.</li>
                <li>Metro, Marmaray, vapur ve minibüs için güncel bir veri seti yayımlamak.</li>
                <li>Tabloları kaynak sistemden, araya tablo programı girmeden, UTF-8 ve virgülle ayrılmış olarak dışa aktarmak.</li>
                <li>Tabloları tek bir GTFS zip dosyasında toplamak.</li>
                <li>10EK ve 8A’daki sıra numaralarını düzeltmek.</li>
              </ol>
            ))}
            {section('Şimdiden iyi olanlar', (
              <ul>
                <li>Açık lisans, kayıt istemeyen doğrudan indirme ve düzenli bir veri sayfası.</li>
                <li>Portal, ikinci setin güncellenmeyeceğini ve her kurumun verisinin son güncelleme tarihini açıkça yazıyor.</li>
                <li>İETT verisinde bütün seferler bilinen bir hatta, bütün durak saatleri bilinen bir durağa bağlı.</li>
                <li>İETT verisinde her seferin ilk ve son durağında saat var.</li>
                <li>İETT durak adlarında Türkçe harfler doğru.</li>
              </ul>
            ))}
            {section('Kapsam', (
              <ul>
                <li><strong>Kontrol edildi:</strong> yukarıdaki iki veri seti.</li>
                <li><strong>Kontrol edilmedi:</strong> İETT, Metro İstanbul ve diğer kurumların web servisleri. İkinci set tarihi geçmiş olduğu için bu rapor İstanbul’un bugünkü metro, Marmaray, vapur ve minibüs hizmetini anlatmaz.</li>
              </ul>
            ))}
            {section('Kaynak ve lisans', (
              <ul>
                <li><a href={IETT_PAGE}>İETT GTFS verisi</a>, yayımcı İETT, sayfa güncellemesi 21 Nisan 2026.</li>
                <li><a href={TRANSPORT_PAGE}>Toplu ulaşım GTFS verisi</a>, yayımcı İBB Bilgi İşlem Dairesi Başkanlığı, sayfa güncellemesi 12 Mart 2025.</li>
                <li>Lisans: <a href={IBB_LICENSE}>İstanbul Büyükşehir Belediyesi Açık Veri Lisansı</a>. Atıf 4.0 Uluslararası (CC BY 4.0) kapsamında lisanslanan kamu sektörü bilgilerini içerir.</li>
              </ul>
            ))}
            {section('Bu kontrol hakkında', <>
              <p>Kontrolü Transitloom, herkese açık veriyle yaptı. İBB, İETT ve adı geçen diğer kurumlar Transitloom’un müşterisi değildir ve kontrole katılmadı. Hata ve uyarı sayıları MobilityData GTFS doğrulayıcısı 8.0.1’den alındı. Satır, sefer ve örnek sayıları dosyalardan yaptığımız kendi sayımımızdır.</p>
              <p>Teknik kontrol, tarifenin sokaktaki hizmetle aynı olduğunu kanıtlamaz. Google veya Moovit’in bu veriyi nasıl okuduğunu denemedik.</p>
            </>)}
            {appendix('Ek: değiştirdiğimiz deneme kopyası', <>
              <p><strong>Bu bölüm İBB’nin dosyalarını değil, bizim değiştirdiğimiz kopyayı anlatır.</strong> Amacımız, biçim sorunu çözülünce geriye ne kaldığını görmekti. Kopyayı yayımlamadık.</p>
              {table(['', 'İETT kopyası', 'Toplu ulaşım kopyası'], [
                ['Kalan hata', '45 (yukarıdaki 45 sefer)', '482'],
                ['Araç tabloları okudu mu?', 'Evet', 'Evet'],
              ])}
              <h3>İETT kopyasında yaptığımız değişiklikler</h3>
              <ul>
                <li>4 tabloda ayırıcıyı noktalı virgülden virgüle çevirdik.</li>
                <li>15.386 durakta ondalık ayırıcıyı ilk iki rakamdan sonraya koyduk.</li>
                <li>1 durakta enleme karışan tarih ve saati ayıkladık.</li>
                <li>3 durakta kaymış sütunları düzelttik ve yuvarlanmış koordinatı kullandık. Bu üç konum kilometrelerce yanlış olabilir.</li>
                <li>9.067 hat adında, 522 hat kodunda ve 1.755 açıklamada Türkçe harfleri geri getirdik.</li>
                <li>13 hat satırında kaymış sütunları yerine koyduk; numarası olmayan 5 satırı dışarıda bıraktık.</li>
                <li><code>stops</code> tablosundaki adsız ve boş son sütunu çıkardık.</li>
              </ul>
              <h3>Toplu ulaşım kopyasında yaptığımız değişiklikler</h3>
              <ul>
                <li>5 tabloyu Windows-1254 kodlamasından UTF-8’e çevirdik.</li>
                <li>Tamamı tırnak içine alınmış 3 satırı açtık.</li>
                <li>5 web adresindeki Türkçe harfleri adres biçimine çevirdik.</li>
              </ul>
              <p>İkinci sette kalan 482 hatanın 234’ü durak sırası, saat ve mesafeyle, 184’ü güzergâh çizimindeki mesafelerle, 64’ü bitişi başlangıçtan önce görünen sefer aralıklarıyla (örneğin 23:50 – 01:00) ilgili. Setin tarihi geçtiği için bunlar bugünkü yolcuyu etkilemiyor.</p>
            </>)}
            {appendix('Ek: dosya parmak izleri (SHA-256)', table(['Dosya', 'Parmak izi'], [...fingerprints('İETT', iettFiles), ...fingerprints('Toplu ulaşım', transportFiles)]))}
          </>
        ),
      },
    },
  },
  {
    id: 'tokyo',
    checked: '2026-12-25',
    text: {
      en: {
        title: 'Tokyo: Toei buses and trains',
        description: 'A check of the open timetable data of Toei buses and trains in Tokyo: what is in it, what affects riders, what only the publisher can fix and what is already good.',
        result: 'Both files are in good order. On one bus line, 88 trips have no usable route path for the map.',
        publisher: 'Bureau of Transportation, Tokyo Metropolitan Government',
        short: (
          <ul>
            <li><strong>Both files are in good order.</strong> The check found no errors, and both timetables cover the check day and the weeks after it.</li>
            <li><strong>One detail affects riders.</strong> On bus line {ja('東22')}, 88 trips have no usable route path for the map.</li>
            <li><strong>This is Toei only.</strong> Tokyo Metro, JR East and the private railways are not in this report.</li>
          </ul>
        ),
        body: (
          <>
            {section('What is in the data', <>
              {table(['', 'Toei Bus', 'Toei trains'], [
                ['Lines', '150', '6'],
                ['Stops', '5,367', '149'],
                ['Trips in the file', '62,798', '5,600'],
                ['Trips on the check day (a Friday)', '14,891', '2,817'],
                ['Service dates', '25 December 2026 – 24 December 2029', '21 November 2026 – 31 December 2027'],
                ['Errors', '0', '0'],
                ['Warnings', '419', '4'],
                ['Live data', 'Address answers without a key', 'Address answers without a key'],
              ])}
              <p>The six rail lines are the Asakusa, Mita, Shinjuku and Oedo subway lines, the Nippori-Toneri Liner and the Tokyo Sakura Tram. We did not check the content of the live data.</p>
            </>)}
            {section('What affects riders', (
              <ol>
                <li><strong>The map path of some {ja('東22')} trips.</strong> For 88 trips between Kinshicho Station ({ja('錦糸町駅前')}) and Monzen-nakacho ({ja('門前仲町')}), the drawn path is one point repeated twice, 2.7 to 4.7 km from the stops. The stops and times are there, but a map cannot draw the route. This causes 35 of the 60 distance warnings.</li>
                <li><strong>A small offset at Edagawa 2-chome ({ja('枝川二丁目')}).</strong> The stop is 116 to 129 metres from the drawn path in 17 more warnings. The last 8 warnings are at five other stops, 111 to 190 metres away. These need a local check, and some may be normal.</li>
              </ol>
            ))}
            {section('Warnings that do not matter', table(['Count', 'Warning', 'Why it does not matter'], [
              ['315 (bus), 3 (trains)', 'Names should use capital and small letters', 'The names are in Japanese, which has no capital letters'],
              ['43 (bus)', 'The fare table does not name the agency', 'The file has only one agency'],
              ['1 in each file', 'No contact address for questions about the data', 'Riders do not see it, but it is easy to add'],
            ]))}
            {section('What only the publisher can fix', <p>The paths <code>60203-1</code> and <code>60203-2</code> of line {ja('東22')}, and the position or path at Edagawa 2-chome.</p>)}
            {section('What is already good', <p>No errors in either file, an open licence, direct download without registration, and live data addresses that answer without a key.</p>)}
            {section('Coverage', (
              <ul>
                <li><strong>Checked:</strong> the Toei Bus file and the Toei train file.</li>
                <li><strong>Not checked:</strong> Tokyo Metro (a GTFS dataset is listed under another licence, and its page shows no direct download address), JR East, the private railways, and other bus operators, including small municipal services.</li>
              </ul>
            ))}
            {section('Source and licence', <>
              {table(['', 'Toei Bus', 'Toei trains'], [
                ['Publisher', 'Bureau of Transportation, Tokyo Metropolitan Government, through the Association for Open Data of Public Transportation', 'The same'],
                ['Page', link(TOEI_BUS_PAGE, 'Bus information'), link(TOEI_TRAIN_PAGE, 'Train information')],
                ['File date', '24 December 2026, 20:34 UTC', '8 December 2026, 00:21 UTC'],
                ['Size', '8,597,817 bytes', '779,888 bytes'],
                ['Licence', CC_BY, CC_BY],
              ])}
              <p>The publisher renewed the Toei Bus file after our check. The new file, dated 25 December 2026, 19:35 UTC, has 65,593 trips. The findings on line {ja('東22')} and at Edagawa 2-chome are the same.</p>
              <p>Credit: Bureau of Transportation, Tokyo Metropolitan Government / Association for Open Data of Public Transportation, Bus information and Train information, Creative Commons License Attribution 4.0 International.</p>
            </>)}
            {section('About this check', <>
              <p>Transitloom ran this check on public data. The publisher is not a customer of Transitloom and did not take part. Error and warning counts come from the MobilityData GTFS validator 8.0.1. Trips per day and the examples are our own count from the same files.</p>
              <p>A technical check does not prove that the timetable matches the street. We did not test how Google or Moovit read the files.</p>
            </>)}
            {appendix('Appendix: file fingerprints (SHA-256)', table(['File', 'Fingerprint'], [['Toei Bus', code(toeiFiles[0])], ['Toei trains', code(toeiFiles[1])]]))}
          </>
        ),
      },
      tr: {
        title: 'Tokyo: Toei otobüsleri ve raylı hatları',
        description: 'Tokyo’daki Toei otobüslerinin ve raylı hatlarının açık tarife verisinin kontrolü: içinde ne var, yolcuyu ne etkiliyor, neyi yalnızca yayımcı düzeltebilir ve şimdiden neler iyi.',
        result: 'İki dosya da iyi durumda. Bir otobüs hattında 88 seferin haritada çizilebilecek bir güzergâhı yok.',
        publisher: 'Tokyo Büyükşehir Yönetimi Ulaşım Bürosu',
        short: (
          <ul>
            <li><strong>İki dosya da iyi durumda.</strong> Kontrolde hata çıkmadı; iki tarife de kontrol gününü ve sonraki haftaları kapsıyor.</li>
            <li><strong>Yolcuyu etkileyen bir ayrıntı var.</strong> {ja('東22')} otobüs hattında 88 seferin haritada çizilebilecek bir güzergâhı yok.</li>
            <li><strong>Rapor yalnızca Toei’yi kapsıyor.</strong> Tokyo Metro, JR East ve özel demiryolları bu raporda yok.</li>
          </ul>
        ),
        body: (
          <>
            {section('Veride ne var', <>
              {table(['', 'Toei otobüsleri', 'Toei raylı hatları'], [
                ['Hat', '150', '6'],
                ['Durak', '5.367', '149'],
                ['Dosyadaki sefer', '62.798', '5.600'],
                ['Kontrol günündeki sefer (cuma)', '14.891', '2.817'],
                ['Hizmet tarihleri', '25 Aralık 2026 – 24 Aralık 2029', '21 Kasım 2026 – 31 Aralık 2027'],
                ['Hata', '0', '0'],
                ['Uyarı', '419', '4'],
                ['Canlı veri', 'Adres anahtarsız yanıt veriyor', 'Adres anahtarsız yanıt veriyor'],
              ])}
              <p>Altı raylı hat şunlar: Asakusa, Mita, Shinjuku ve Oedo metro hatları, Nippori-Toneri Liner ve Tokyo Sakura Tram. Canlı verinin içeriğini kontrol etmedik.</p>
            </>)}
            {section('Yolcuyu etkileyen bulgular', (
              <ol>
                <li><strong>Bazı {ja('東22')} seferlerinin haritadaki güzergâhı.</strong> Kinshicho İstasyonu ({ja('錦糸町駅前')}) ile Monzen-nakacho ({ja('門前仲町')}) arasındaki 88 seferde güzergâh çizimi, iki kez yazılmış tek bir noktadan oluşuyor ve bu nokta duraklardan 2,7 ile 4,7 km uzakta. Duraklar ve saatler var, ama harita güzergâhı çizemiyor. 60 mesafe uyarısının 35’i bundan kaynaklanıyor.</li>
                <li><strong>Edagawa 2-chome ({ja('枝川二丁目')}) durağında küçük bir kayma.</strong> 17 uyarıda durak, çizilen güzergâhtan 116 ile 129 metre uzakta. Son 8 uyarı beş başka durakta ve uzaklık 111 ile 190 metre arasında. Bunlara yerinde bakmak gerekir; bazıları normal olabilir.</li>
              </ol>
            ))}
            {section('Önemsiz uyarılar', table(['Sayı', 'Uyarı', 'Neden önemsiz'], [
              ['315 (otobüs), 3 (raylı)', 'Adlarda büyük ve küçük harf birlikte kullanılmalı', 'Adlar Japonca; Japoncada büyük harf yok'],
              ['43 (otobüs)', 'Ücret tablosunda kurum adı yazmıyor', 'Dosyada zaten tek kurum var'],
              ['Her dosyada 1', 'Veriyle ilgili sorular için iletişim adresi yok', 'Yolcu bunu görmez, ama eklemesi kolay'],
            ]))}
            {section('Yalnızca yayımcının düzeltebileceği işler', <p>{ja('東22')} hattının <code>60203-1</code> ve <code>60203-2</code> numaralı güzergâh çizimleri ile Edagawa 2-chome’deki durak konumu veya güzergâh çizimi.</p>)}
            {section('Şimdiden iyi olanlar', <p>İki dosyada da hata yok. Lisans açık, dosyalar kayıt istemeden doğrudan indiriliyor ve canlı veri adresleri anahtarsız yanıt veriyor.</p>)}
            {section('Kapsam', (
              <ul>
                <li><strong>Kontrol edildi:</strong> Toei otobüs dosyası ve Toei raylı hat dosyası.</li>
                <li><strong>Kontrol edilmedi:</strong> Tokyo Metro (bir GTFS veri seti başka bir lisansla listeleniyor ve sayfasında doğrudan indirme adresi görünmüyor), JR East, özel demiryolları ve küçük belediye servisleri dahil diğer otobüs işletmeleri.</li>
              </ul>
            ))}
            {section('Kaynak ve lisans', <>
              {table(['', 'Toei otobüsleri', 'Toei raylı hatları'], [
                ['Yayımcı', <>Tokyo Büyükşehir Yönetimi Ulaşım Bürosu (<span lang="en">Bureau of Transportation, Tokyo Metropolitan Government</span>), <span lang="en">Association for Open Data of Public Transportation</span> aracılığıyla</>, 'Aynı'],
                ['Sayfa', link(TOEI_BUS_PAGE, 'Otobüs verisi'), link(TOEI_TRAIN_PAGE, 'Raylı hat verisi')],
                ['Dosya tarihi', '24 Aralık 2026, 20:34 UTC', '8 Aralık 2026, 00:21 UTC'],
                ['Boyut', '8.597.817 bayt', '779.888 bayt'],
                ['Lisans', CC_BY, CC_BY],
              ])}
              <p>Yayımcı, Toei otobüs dosyasını kontrolümüzden sonra yeniledi. 25 Aralık 2026, 19:35 UTC tarihli yeni dosyada 65.593 sefer var. {ja('東22')} hattındaki ve Edagawa 2-chome durağındaki bulgular aynı.</p>
              <p>Atıf: <span lang="en">Bureau of Transportation, Tokyo Metropolitan Government / Association for Open Data of Public Transportation, Bus information and Train information, Creative Commons License Attribution 4.0 International</span>.</p>
            </>)}
            {section('Bu kontrol hakkında', <>
              <p>Kontrolü Transitloom, herkese açık veriyle yaptı. Yayımcı, Transitloom’un müşterisi değildir ve kontrole katılmadı. Hata ve uyarı sayıları MobilityData GTFS doğrulayıcısı 8.0.1’den alındı. Günlük sefer sayıları ve örnekler aynı dosyalardan yaptığımız kendi sayımımızdır.</p>
              <p>Teknik kontrol, tarifenin sokaktaki hizmetle aynı olduğunu kanıtlamaz. Google veya Moovit’in bu dosyaları nasıl okuduğunu denemedik.</p>
            </>)}
            {appendix('Ek: dosya parmak izleri (SHA-256)', table(['Dosya', 'Parmak izi'], [['Toei otobüsleri', code(toeiFiles[0])], ['Toei raylı hatları', code(toeiFiles[1])]]))}
          </>
        ),
      },
    },
  },
]
