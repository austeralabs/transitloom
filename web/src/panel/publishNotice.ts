import { modeLabel } from '../format'
import { msg, t } from '../i18n'
import type { PublishResult } from './adminApi'

const PUBLISH_ERRORS: Record<string, string> = {
  no_publishable_feeds: msg('There is no valid data to publish.'),
  map_not_found: msg('The map file was not found.'),
  import_failed: msg('The routing engine could not load the data.'),
  engine_start_failed: msg('The new routing engine could not be started.'),
  engine_not_ready: msg('The new routing engine was not ready in time.'),
  routing_comparison_failed: msg('The server could not compare the current and proposed transit routes.'),
  routing_corridors_lost: msg('The new timetable lost a public transport connection.'),
  interrupted: msg('Publishing stopped halfway when the server restarted; publish again.'),
  no_previous_release: msg('There is no previous version to return to.'),
  previous_files_missing: msg('The previous version’s files no longer exist.'),
}

function failureReason(result: PublishResult) {
  const code = result.error ?? ''
  const prefix = 'smoke_test_failed:'
  if (code.startsWith(prefix)) {
    return t('No sample trip used public transport from "{feed}".', { feed: code.slice(prefix.length) })
  }
  if (code === 'routing_corridors_lost' && result.impact) {
    return t('The new timetable lost public transport for {lost} of {total} sample trips.', {
      lost: result.impact.lostCorridors, total: result.impact.sampledCorridors,
    })
  }
  return t(PUBLISH_ERRORS[code] ?? msg('Something unexpected went wrong.'))
}

export function describePublish(result: PublishResult): { kind: 'ok' | 'error'; text: string } {
  if (result.status !== 'active') {
    return { kind: 'error', text: t('Publication stopped. {reason} The current version stays live.', { reason: failureReason(result) }) }
  }
  const excluded = result.excluded.length > 0 ? t(' Not published: {v0}.', { v0: result.excluded.join(', ') }) : ''
  const rejected = result.rejected?.length ? t(' Changes to {v0} failed the check, so riders keep seeing the old version; see the Check tab.', { v0: result.rejected.join(', ') }) : ''
  const outside = result.outsidePackage?.length ? t(' There is {v0} data, but it is not in the city’s package and is not shown to riders.', { v0: result.outsidePackage.map((mode) => modeLabel(mode)).join(', ') }) : ''
  const slower = result.impact && result.impact.slowerCorridors > 0 ? t(' {slower} sample corridor is up to {minutes} min slower.| {slower} sample corridors are up to {minutes} min slower.', { slower: result.impact.slowerCorridors, minutes: result.impact.maxAddedMinutes }) : ''
  const text = t('Published: {v0}.{excluded}{rejected}{outside}', { v0: result.feeds.join(', '), excluded, rejected, outside }) + slower
  return { kind: 'ok', text }
}
