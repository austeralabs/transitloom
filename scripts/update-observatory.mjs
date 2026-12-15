#!/usr/bin/env node
// Fetches the public MobilityData Mobility Database catalog (feeds_v2.csv) and aggregates per-country open
// transit data metrics into web/src/site/observatory.json. Zero external dependencies (Node 22+).
import { writeFile } from 'node:fs/promises'
import { resolve } from 'node:path'

const CATALOG_URL = process.env.MOBILITY_DATABASE_CSV_URL || 'https://files.mobilitydatabase.org/feeds_v2.csv'
const OUTPUT_PATH = resolve(import.meta.dirname, '../web/src/site/observatory.json')

/** RFC 4180 CSV parser handling quoted fields and embedded newlines. */
function parseCsv(text) {
  const rows = []
  let row = []
  let field = ''
  let inQuotes = false

  for (let i = 0; i < text.length; i++) {
    const ch = text[i]
    if (inQuotes) {
      if (ch === '"') {
        if (text[i + 1] === '"') {
          field += '"'
          i++
        } else {
          inQuotes = false
        }
      } else {
        field += ch
      }
      continue
    }
    if (ch === '"') {
      inQuotes = true
    } else if (ch === ',') {
      row.push(field)
      field = ''
    } else if (ch === '\r') {
      continue
    } else if (ch === '\n') {
      row.push(field)
      if (row.length > 1 || row[0] !== '') rows.push(row)
      row = []
      field = ''
    } else {
      field += ch
    }
  }
  if (field !== '' || row.length > 0) {
    row.push(field)
    rows.push(row)
  }
  return rows
}

async function main() {
  const res = await fetch(CATALOG_URL, { headers: { 'User-Agent': 'Transitloom-Observatory/1.0 (+https://transitloom.com)' } })
  if (!res.ok) throw new Error(`Failed to fetch Mobility Database CSV: HTTP ${res.status}`)
  const csv = await res.text()
  const rows = parseCsv(csv)
  if (rows.length < 2) throw new Error('Mobility Database CSV is empty')

  const header = rows[0]
  const col = (name) => header.indexOf(name)
  const idx = {
    dataType: col('data_type'),
    country: col('location.country_code'),
    municipality: col('location.municipality'),
    provider: col('provider'),
    status: col('status'),
    minLat: col('location.bounding_box.minimum_latitude'),
    maxLat: col('location.bounding_box.maximum_latitude'),
    minLon: col('location.bounding_box.minimum_longitude'),
    maxLon: col('location.bounding_box.maximum_longitude'),
  }
  if (idx.dataType < 0 || idx.country < 0) {
    throw new Error('Unexpected Mobility Database CSV schema')
  }

  const countries = new Map()

  for (let i = 1; i < rows.length; i++) {
    const r = rows[i]
    const code = (r[idx.country] || '').trim().toUpperCase()
    if (!/^[A-Z]{2}$/.test(code)) continue
    const dataType = (r[idx.dataType] || '').trim().toLowerCase()
    if (dataType !== 'gtfs' && dataType !== 'gtfs_rt') continue

    let entry = countries.get(code)
    if (!entry) {
      entry = {
        code,
        gtfsFeeds: 0,
        realtimeFeeds: 0,
        activeGtfs: 0,
        inactiveGtfs: 0,
        providers: new Set(),
        cities: new Set(),
        latSum: 0,
        lonSum: 0,
        coordCount: 0,
      }
      countries.set(code, entry)
    }

    const status = (r[idx.status] || 'active').trim().toLowerCase()
    const isInactive = status === 'inactive' || status === 'deprecated'
    if (dataType === 'gtfs') {
      entry.gtfsFeeds++
      if (isInactive) entry.inactiveGtfs++
      else entry.activeGtfs++
    } else if (dataType === 'gtfs_rt') {
      entry.realtimeFeeds++
    }

    const provider = (r[idx.provider] || '').trim()
    if (provider) entry.providers.add(provider)
    const city = (r[idx.municipality] || '').trim()
    if (city) entry.cities.add(city)

    const minLat = Number.parseFloat(r[idx.minLat])
    const maxLat = Number.parseFloat(r[idx.maxLat])
    const minLon = Number.parseFloat(r[idx.minLon])
    const maxLon = Number.parseFloat(r[idx.maxLon])
    if (Number.isFinite(minLat) && Number.isFinite(maxLat) && Number.isFinite(minLon) && Number.isFinite(maxLon)) {
      entry.latSum += (minLat + maxLat) / 2
      entry.lonSum += (minLon + maxLon) / 2
      entry.coordCount++
    }
  }

  const list = [...countries.values()]
    .map((e) => ({
      code: e.code,
      gtfsFeeds: e.gtfsFeeds,
      realtimeFeeds: e.realtimeFeeds,
      activeGtfs: e.activeGtfs,
      inactiveGtfs: e.inactiveGtfs,
      providerCount: e.providers.size,
      sampleCities: [...e.cities].slice(0, 6),
      lat: e.coordCount > 0 ? Number((e.latSum / e.coordCount).toFixed(2)) : null,
      lon: e.coordCount > 0 ? Number((e.lonSum / e.coordCount).toFixed(2)) : null,
    }))
    .sort((a, b) => b.gtfsFeeds - a.gtfsFeeds || a.code.localeCompare(b.code))

  const payload = {
    source: 'MobilityData Mobility Database',
    sourceUrl: 'https://mobilitydatabase.org/',
    updatedAt: new Date().toISOString().slice(0, 10),
    countries: list,
  }

  await writeFile(OUTPUT_PATH, `${JSON.stringify(payload, null, 2)}\n`, 'utf8')
  console.log(`Wrote ${list.length} countries to ${OUTPUT_PATH}`)
}

main().catch((err) => {
  console.error(err)
  process.exit(1)
})
