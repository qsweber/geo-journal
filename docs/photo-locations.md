# Photo locations

Every ready photo carries a `location`: the continent, country, state or province, and (in the
US) county it was taken in. It is worked out once, on the server, from the photo's latitude and
longitude, and stored on the photo record, so every client sees the same answer and none of them
has to call a geocoding service.

## What is stored

```json
"location": {
  "status": "ok",
  "continent": "NA",
  "country": "US",
  "country_name": "United States of America",
  "ne_country": "USA",
  "subdivision": "US-OR",
  "subdivision_name": "Oregon",
  "ne_subdivision": "USA-3525",
  "county": "41051",
  "county_name": "Multnomah",
  "distance_km": 0,
  "source": "naturalearth-v5.1.2",
  "version": 1,
  "geocoded_at": 1765854000
}
```

`geo.Location` (`internal/geo/locator.go`) documents each field. `source`, `version` and
`geocoded_at` are stored but not returned by the API; see [API.md](../API.md) for what is.

Locations hold **codes**, not just names, so any map can be joined on them:

- `continent`, `country` (ISO 3166-1 alpha-2), `subdivision` (ISO 3166-2) and `county` (FIPS)
  are standard codes most boundary datasets carry. They are left out where none exists.
- `ne_country` and `ne_subdivision` are Natural Earth's own ids, which every region has. A map
  drawn from the same Natural Earth files can always join on them, even for the regions with no
  ISO code.

The latitude and longitude stay on the photo too. They are the source of truth: a location is a
cache of "which shapes is this point in", and can be recomputed from them at any time (see
[Changing what is stored](#changing-what-is-stored)).

## How it is computed

`internal/geo` looks the point up in [Natural Earth](https://www.naturalearthdata.com/)'s
public-domain 1:10m boundaries, embedded in the S3 upload Lambda and the backfill command as
`internal/geo/geodata/boundaries.gob.gz` (about 4 MB). There is no network call, so a lookup takes
microseconds and always gives the same answer for the same data.

1. Find the state or province containing the point (`ne_10m_admin_1_states_provinces`). Its
   country gives `country` and `continent`.
2. If no state or province contains it, try the few countries that have none of their own, such
   as Bir Tawil (`ne_10m_admin_0_countries`).
3. In a state or territory with counties, find the county containing the point, among that
   state's counties only (`ne_10m_admin_2_counties`).
4. If nothing contains the point, place it in the nearest region within 10 km and record how far
   away it is in `distance_km`. Coastlines are generalized, so a photo taken on a beach, a pier or
   a boat close to shore often falls just outside its region.
5. Otherwise the location's `status` is `no_match`: the point is out at sea, or at 0,0.

The S3 upload Lambda does this when a photo's file lands, in the same write that marks it
`READY` ([photo-uploads.md](photo-uploads.md)). Pending photos have no location.

### Accuracy and quirks

- Boundaries are simplified by up to about 55 m and stored to about 11 m, on top of the 1:10m
  data's own generalization. A photo within a few hundred metres of a border can land on the
  wrong side of it.
- State shapes include their waters: a photo out on Lake Michigan is in Illinois.
- Each country is on exactly one continent, as Natural Earth assigns it: all of Russia is in
  Europe and all of Turkey, Istanbul included, is in Asia. Remote islands such as the British
  Indian Ocean Territory have no continent.
- Natural Earth has no ISO code for 13 places, such as Northern Cyprus and Somaliland, and only
  placeholder ISO 3166-2 codes (like `XK-X02~`) for about 190 states and provinces. Those codes
  are left out; the Natural Earth ids are still set.
- The three US Virgin Islands counties are left out: Natural Earth gives the islands no ISO codes,
  so their counties can't be linked to them. Each is a whole island, which `subdivision_name`
  already names.
- US territories are countries of their own, as in ISO 3166-1: Puerto Rico is `country` `PR`, with
  `subdivision` `US-PR` and its municipios as counties.

## Changing what is stored

`geo.Version` identifies what `Locate` produces. To change it (new Natural Earth data, a new field,
different rules):

1. To update the boundaries, set `NATURAL_EARTH_VERSION` in the Makefile and run
   `make geodata`, which downloads that release and rebuilds the embedded file. The build is
   reproducible: the same release always gives a byte-identical file.
2. Bump `geo.Version`, and update the tests and these docs.
3. Deploy. New photos get the new location as soon as the S3 upload Lambda is updated.
4. Run the backfill against each stage, which recomputes every ready photo whose location is
   missing or has an older `version`:

   ```bash
   AWS_PROFILE=... AWS_REGION=us-west-2 RECORDS_TABLE=geo-journal-dev-records \
     go run ./cmd/backfilllocations -dry-run   # report what it would set
   AWS_PROFILE=... AWS_REGION=us-west-2 RECORDS_TABLE=geo-journal-dev-records \
     go run ./cmd/backfilllocations
   ```

   It scans the whole records table, writes only the photos that need it, and is safe to run
   again. It needs `dynamodb:Scan` and `dynamodb:UpdateItem` on the table.

Run the backfill once after first deploying this, to set the location of photos uploaded before
locations were stored.
