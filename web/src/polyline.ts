/** Decodes an encoded polyline into [longitude, latitude] pairs, the order maps expect. */
export function decodePolyline(encoded: string, precision: number): [number, number][] {
  const factor = 10 ** precision
  const points: [number, number][] = []
  let index = 0
  let latitude = 0
  let longitude = 0

  const next = () => {
    let shift = 0
    let result = 0
    let byte: number
    do {
      byte = encoded.charCodeAt(index++) - 63
      // Multiplication instead of bit shifts: precision 6 and above can overflow 32 bits.
      result += (byte & 0x1f) * 2 ** shift
      shift += 5
    } while (byte >= 0x20 && index < encoded.length)
    return result % 2 === 1 ? -(result + 1) / 2 : result / 2
  }

  while (index < encoded.length) {
    latitude += next()
    longitude += next()
    points.push([longitude / factor, latitude / factor])
  }
  return points
}
