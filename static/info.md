Horstreporter is a tool for ham radio operators. Its goal is to make **current** HF band conditions easy to explore.  
It is an alternative frontend for <a href="https://www.pskreporter.info" target="_blank">pskreporter</a>.  


## Getting started
1. Enter your **locator** (e.g. JO32, FN31AB) or your callsign into the top input box. You can also type the name of a city with more than about 5,000 people and choose it from the list. You can also click the map marker icon to auto-detect your location.
2. Click **Go** (the play button). HorstReporter connects to the live stream and fetches recent FT8/FT4 reports sent or received by you or by stations in your square. It also shows RBN (CW/RTTY) and WSPR spots, which you can switch off under **Layers**.
3. The map fills with spots and keeps updating while the stream is running.

## Features and controls
* **Bands:** Every band in the list has a checkbox to show or hide it. Click the colored chip to show only that band, and click it again to bring the others back. The number next to it is the band's reports in the selected time range, with a small plot of recent activity.
* **Signal filter:** *CW workable* or *SSB workable* hides spots too weak for a CW or SSB contact, *All spots* shows everything. The limits are set under **Display**.
* **Projection:** Switch between *Mercator* (the familiar flat world map) and *Azimuthal* (a great-circle view centered on your location, handy for reading beam headings and distances).
* **Styles:** Choose how to visualize the data:
    * *Grid:* Groups spots into Maidenhead squares. Color indicates the dominant band, opacity indicates signal strength.
    * *Active area:* Colors each region by the band with the most activity there. Diagonal stripes show a second band that is almost as active. Single spots appear as dots.

* **Settings:** Two buttons below the band list each open a small panel. **Layers** switches map overlays and spot sources (RBN, WSPR, DXCC labels, country colors), and **Display** sets spot age, SNR thresholds, area smoothing, auto-zoom and more.
* If you don't see enough data for your square, try enabling **Adj. squares** (adjacent squares) under **Display**, which also pulls data from the 8 grid squares around you.

## Conditions
The **Conditions** button at the top right of the map opens a panel for your locator, with two views:

* **Now:** a summary at the top gives a rough idea of whether it is worth turning the radio on. Below it, every band has a short activity label and its report count compared with what is normal for this time of day. Click a band name to see the numbers behind its label. Next to that are a small distance / SNR plot and a grid of world regions, which shows where the band is open from your area. An empty cell can say *closed* (stations are active at both ends, but no digital or CW report connects them) or *nobody there* (no stations heard there now). *Closed* says nothing about SSB. A cell without a reason stays blank. Click a reason to read more.
* **Typical:** the usual openings by time of day. The list at the top also says how strong the band is today, whether the path is open now, and on some bands whether an opening is likely or doubtful today.

**Kp:** the line at the top shows the planetary magnetic index now and in the last 24 hours. From Kp 5 there is a magnetic storm, and long paths can fail. Paler bars are preliminary values.

A time range selector sets the period for the activity labels and the plots (15 min, 30 min or 1 h), and the **?** button explains the labels.

Click a region cell with reports to show only that band and region on the map. Click the cell again, or the **Clear filter** button on the map, to show everything.

While the panel is closed, **hot-band pills** on the map name the bands that look worth trying right now. Click one to focus that band.

## Map interaction
* Hover over colored map features to see detailed statistics (Min/Max/Avg SNR) and top reports for that area.
* Double-click the map to set a new locator and refresh the data.

## Origin
Made by DL9ET (<a href="https://mastodon.radio/@dl9et" target="_blank">English Mastodon</a>, <a href="https://radiosocial.de/@dl9et" target="_blank">German Mastodon</a>, <a href="https://www.qrz.com/db/DL9ET" target="_blank"> on QRZ</a>) to ~~scratch an itch~~ discover SSB DX opportunities. 


This is based on me watching DK3JF scout the airwaves with WSJTX in Morokulien. I whipped something up based on our SDR's feed, which was very useful. Later I realized that you usually don't need an SDR: the WSJT-X of the OM next door is good enough. So horstreporter now uses pskreporter data from your square.

If you are interested in this approach, have a look at <a href="https://hf.dxview.org" target="_blank">https://hf.dxview.org</a>.

As with everything ham radio, this should be considered experimental and may implode any moment.  95% of this was created with Google Gemini. Contact me for feedback or requests.  
More information may be available in my blog: <a href="https://dl9et.darc.de/tags/horstreporter/" target="_blank">https://dl9et.darc.de/tags/horstreporter/</a>

The green plushy dragon at the bottom of the sidebar is called "Horst-Kevin". He tells you when a band opens. Click him to open his panel, where you can set his tone and language (English or German). Tick "Desktop notifications" there and he also sends a desktop notification while the horstreporter tab is in the background.

## Implementation note
Horstreporter subscribes to the pskreporter feed *once* and does the filtering for each client itself, so that it doesn't overload the pskreporter servers. Horstreporter also maintains a short history so that new clients don't have to wait for data to arrive from the event stream. Most visualization and interaction logic is done in the browser, while derived DX condition scoring is computed server-side and exposed via `/api/dx_conditions`.

This project is open-source under Affero GPL.

Data from <a href="https://www.pskreporter.info" target="_blank">PSK Reporter</a> by Philip Gladstone. Live spots from <a href="http://mqtt.pskreporter.info/" target="_blank">mqtt.pskreporter.info</a> by Tom Fanning M0LTE.

City names come from <a href="https://www.geonames.org" target="_blank">GeoNames</a>, license <a href="https://creativecommons.org/licenses/by/4.0/" target="_blank">CC BY 4.0</a>. The list is shortened and converted.

The magnetic index Kp comes from <a href="https://kp.gfz.de/" target="_blank">GFZ Potsdam</a>, license <a href="https://creativecommons.org/licenses/by/4.0/" target="_blank">CC BY 4.0</a>.

The forecast uses <a href="https://github.com/WU6P/VOA" target="_blank">VOA</a> by Nianfeng Li WU6P (MIT license), a JavaScript port of VOACAP by NTIA/ITS. The effective sunspot number of the day comes from <a href="https://prop.kc2g.com/" target="_blank">KC2G</a>, based on ionosondes of the <a href="https://giro.uml.edu/" target="_blank">GIRO</a> network, and the number of the month from <a href="https://www.swpc.noaa.gov/products/predicted-sunspot-number-and-radio-flux" target="_blank">NOAA SWPC</a>.

## Imprint and privacy

Ingomar Otter DL9ET, Vortlager Damm 6, Lengerich, Germany

The server horstreporter.kgbvax.net does not process any personal data as defined by GDPR.  User preferences are remembered in the user's browser using "local storage".  
