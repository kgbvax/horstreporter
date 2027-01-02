Horstreporter はアマチュア無線家のためのツールです。**現在の** HF バンドのコンディションを手軽に探れるようにすることを目的としています。  
実質的には <a href="https://www.pskreporter.info" target="_blank">pskreporter</a> の代替フロントエンドです。  


## はじめに
1. 上部の入力欄に**ロケーター**（例：JO32、FN31AB）を入力します。マーカーアイコン をクリックして現在地を自動検出することもできます。
2. **Go**（再生ボタン）をクリックします。HorstReporter がライブストリームに接続し、あなた自身またはあなたのグリッド内の局が送信側・受信側として現れた最近の FT8/FT4 レポートを取得します。RBN（CW/RTTY）と WSPR のスポットも表示します。これらは **Layers** でオフにできます。
3. 地図が埋まっていく様子をご覧ください。ストリームが動作している間、データはリアルタイムで更新されます。

## 機能と操作
* **バンド：** 一覧の各バンドには、表示／非表示を切り替えるチェックボックスがあります。色付きのラベルをクリックするとそのバンドだけを表示し、もう一度クリックすると他のバンドが戻ります。横の数字は選択した期間内のそのバンドのレポート数で、最近の活動を示す小さなグラフも付きます。
* **信号フィルター：** *CW workable* または *SSB workable* は、CW や SSB の交信には弱すぎるスポットを隠します。*All spots* はすべて表示します。しきい値は **Display** で設定します。
* **投影法：** *Mercator*（おなじみの平面世界地図）と *Azimuthal*（現在地を中心とした大圏図 — ビームの方位や距離を読み取るのに便利）を切り替えられます。
* **スタイル：** データの可視化方法を選びます：
    * *Grid：* スポットをメイデンヘッド・スクエアごとにまとめます。色は主要なバンド、不透明度は信号強度を表します。
    * *Active area：* 各地域を、そこで最も活発なバンドの色で塗ります。ほぼ同じくらい活発な2番目のバンドは斜線で示します。単独のスポットは点で表示します。

* **設定：** バンドリストの下にある 2 つのボタンで、それぞれ小さなパネルが開きます。**Layers** では地図のレイヤーとスポットの取得元（RBN、WSPR、DXCC ラベル、国別の色）を切り替え、**Display** ではスポットの最大経過時間、SNR しきい値、エリアの平滑化、自動ズームなどを設定します。
* 自分のスクエアのデータが足りない場合は、**Display** の **Adj. squares** を有効にすると周囲 8 つのスクエアのデータも取得します。

## コンディション
地図の右上にある **Conditions** ボタンで、あなたのロケーター向けのパネルが開きます。表示は 2 種類です。

* **Now：** 上部の要約で、いま無線機の電源を入れる価値があるかの大まかな目安が分かります。その下には、各バンドの活動状況の短い評価と、この時間帯の平常値と比べたレポート数が表示されます。バンド名をクリックすると、評価のもとになった数値が表示されます。その隣には小さな距離／SNR のグラフと世界の地域グリッドがあり、あなたのエリアからどこに向けてバンドが開いているかが分かります。空のマスには *closed*（両側で局が動作しているが、デジタルや CW のレポートでつながっていない）または *nobody there*（いまその地域の局が受信されていない）と表示されることがあります。*closed* は SSB については何も示しません。理由が分からないマスは空のままです。理由をクリックすると説明が表示されます。
* **Typical：** 時間帯ごとの普段の開け方を示します。上のリストには、今日のバンドの強さ、その経路が今開いているかどうか、一部のバンドでは今日開く見込みが高いか低いかも表示します。

**Kp：** 一番上の行に、現在と過去 24 時間の地磁気指数（Kp）を示します。Kp 5 以上は磁気嵐で、遠距離のパスが途絶えることがあります。薄い色の棒は暫定値です。

期間の選択欄で、評価とグラフの対象期間（15 分、30 分、1 時間）を指定します。**?** ボタンは評価の意味を説明します。

レポートのある地域のマスをクリックすると、地図にはそのバンドと地域だけが表示されます。もう一度マスをクリックするか、地図上の **Clear filter** ボタンを押すと、すべての表示に戻ります。

パネルを閉じている間は、地図上の**注目バンドのボタン**が、いま試す価値がありそうなバンドを示します。クリックするとそのバンドに絞り込みます。

## 地図の操作
* 色付きの地図要素にカーソルを合わせると、詳細な統計（最小／最大／平均 SNR）とそのエリアの上位レポートが表示されます。
* 地図上の任意の場所をダブルクリックすると、すばやく新しいターゲットロケーターを設定してデータを更新できます。  



## 由来
DL9ET（<a href="https://mastodon.radio/@dl9et" target="_blank">英語 Mastodon</a>、<a href="https://radiosocial.de/@dl9et" target="_blank">ドイツ語 Mastodon</a>、<a href="https://www.qrz.com/db/DL9ET" target="_blank">QRZ はこちら</a>）が、~~むずむずを掻く~~ SSB の DX チャンスを見つけるために作りました。


きっかけは、Morokulien で DK3JF が WSJT-X を使って電波を探っているのを見たことです。最初は自分たちの SDR のフィードをもとに何かを作り、とても役立ちましたが、後になって SDR は必要ないと気づきました。隣の OM の WSJT-X で十分なのです。そこで現在のアプローチに至りました：自分のグリッドの pskreporter データを使う、というものです。

このアプローチに興味があれば、<a href="https://hf.dxview.org" target="_blank">https://hf.dxview.org</a> をご覧ください。

アマチュア無線のすべてがそうであるように、これも実験的なものとお考えください。いつ崩壊してもおかしくありません。この 95% は Google Gemini で作成されました。ご意見・ご要望はお気軽にご連絡ください。  
詳しい情報はブログにあるかもしれません：<a href="https://dl9et.darc.de/tags/horstreporter/" target="_blank">https://dl9et.darc.de/tags/horstreporter/</a>

サイドバーの一番下にいる緑色のぬいぐるみのドラゴンは「Horst-Kevin」という名前です。バンドが開くと教えてくれます。クリックするとパネルが開き、口調と言語（英語またはドイツ語）を設定できます。そこで「Desktop notifications」にチェックを入れると、horstreporter のタブがバックグラウンドにある間もデスクトップ通知を送ります。

## 実装上のメモ
horstreporter は中核として pskreporter の firehose を *一度だけ* 購読し、各クライアントへの 1:n のファンアウト／フィルタリングを自前で行います。これは pskreporter のサーバーに負荷をかけないための明示的な選択です。また、新しいクライアントがイベントストリームからのデータ到着を待たずに済むよう、短い履歴も保持しています。可視化と操作のロジックの大半はブラウザ側で行われ、DX コンディションのスコアリングはサーバー側で計算され `/api/dx_conditions` で公開されます。

このプロジェクトは Affero GPL のもとでオープンソースです。

データは Philip Gladstone の <a href="https://www.pskreporter.info" target="_blank">PSK Reporter</a>、ライブスポットは Tom Fanning M0LTE の <a href="http://mqtt.pskreporter.info/" target="_blank">mqtt.pskreporter.info</a> によるものです。

都市名のデータは <a href="https://www.geonames.org" target="_blank">GeoNames</a>（ライセンス <a href="https://creativecommons.org/licenses/by/4.0/" target="_blank">CC BY 4.0</a>）を短縮・変換したものです。

地磁気指数 Kp は <a href="https://kp.gfz.de/" target="_blank">GFZ Potsdam</a>（ライセンス <a href="https://creativecommons.org/licenses/by/4.0/" target="_blank">CC BY 4.0</a>）のデータです。

伝搬予測には Nianfeng Li WU6P 氏の <a href="https://github.com/WU6P/VOA" target="_blank">VOA</a>（MIT ライセンス）を使用しています。NTIA/ITS の VOACAP を JavaScript に移植したものです。当日の実効太陽黒点数は、<a href="https://giro.uml.edu/" target="_blank">GIRO</a> ネットワークのイオノゾンデに基づく <a href="https://prop.kc2g.com/" target="_blank">KC2G</a> のデータで、月ごとの黒点数は <a href="https://www.swpc.noaa.gov/products/predicted-sunspot-number-and-radio-flux" target="_blank">NOAA SWPC</a> によるものです。

## 発行者情報とプライバシー

Ingomar Otter DL9ET, Vortlager Damm 6, Lengerich, Germany

サーバー horstreporter.kgbvax.net は、GDPR で定義される個人データを一切処理しません。ユーザーの設定は、ブラウザの「ローカルストレージ」に記憶されます。  
