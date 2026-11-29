# Region master plan

Status: approved for implementation, 2026-11-30. Shared contract for master-service, audit-service, frontend, Kong and tenant provisioning. Change this file first if the contract has to change. Supersedes decision D4 of [office-structure-plan.md](office-structure-plan.md) ("no separate Region master").

## 0. Decisions

| # | Decision |
|---|---|
| R1 | **Region is its own master** in master-service (`regions`), per tenant, shared by all companies of the tenant. |
| R2 | A region is **domestic** (e.g. Surabaya, Makassar) or **international** (e.g. Asia Timur, Timur Tengah, Asia Tengah). |
| R3 | A branch (a `locations` row) belongs to **at most one** region (`locations.region_id`, nullable). |
| R4 | A region has an optional **head** (`head_employee_id`, a master-service employee). |
| R5 | A PKAT activity row may cover **zero, one or more** regions. The RKA (activity plan) shows the regions of its PKAT row with name, head and branches. |
| R6 | The initial region list is chosen in the **Site Generator** (preset `none`, `domestic`, `international`, `mixed`). It is seed data only; tenant admins edit it afterwards. |
| R7 | Audit types (Jenis Kegiatan Audit, Jenis Audit) are unchanged. |
| R8 | Other office-structure work (office levels, office tree, `location_companies`) stays deferred. |

## 1. Schema (master-service, AutoMigrate, additive)

### 1.1 `regions` (new)

| Column | Type | Notes |
|---|---|---|
| id | uuid pk | |
| code | varchar(30) not null | Unique among non-deleted rows (partial unique index). Stored upper-case, trimmed. |
| name | varchar(100) not null | |
| scope | varchar(20) not null default 'DOMESTIC' | `DOMESTIC` or `INTERNATIONAL`. |
| description | text null | |
| head_employee_id | uuid null | Must be an existing employee. |
| sort_order | int not null default 0 | |
| is_active | bool default true | |
| created_at, updated_at, deleted_at | | Soft delete. |

### 1.2 `locations` (additive)

| Column | Type | Notes |
|---|---|---|
| region_id | uuid null, fk regions | Must be an existing, non-deleted region when set. |

## 2. API (master-service, behind Kong at `/api/v1`)

Envelope as today: `{ "success": bool, "data": ..., "message"?, "code"? }`. Readers: any authenticated user. Writers: `masterDataWriters` (same as `/locations`).

### 2.1 Region object

```json
{
  "id": "uuid", "code": "JATIM", "name": "Region Surabaya", "scope": "DOMESTIC",
  "description": "string|null", "head_employee_id": "uuid|null", "head_employee_name": "string|null",
  "sort_order": 10, "is_active": true, "branch_count": 12,
  "created_at": "...", "updated_at": "..."
}
```

`GET /regions/:id` additionally returns:

```json
"branches": [{ "id": "uuid", "name": "KC Surabaya Darmo", "city": "Kota Surabaya", "province": "Jawa Timur", "country": "Indonesia", "is_active": true }]
```

(all non-deleted locations with that `region_id`, sorted by name).

### 2.2 Endpoints

| Method | Path | Notes |
|---|---|---|
| GET | `/regions` | Query, all optional: `scope`, `is_active`, `q` (code or name). Sorted by `sort_order`, then name. |
| GET | `/regions/:id` | Region object + `branches`. |
| POST | `/regions` | Body: `code`, `name`, `scope`, `description?`, `head_employee_id?`, `sort_order?`, `is_active?`. |
| PUT | `/regions/:id` | Same body; partial update (omitted fields keep their value; `head_employee_id: null` clears it). |
| DELETE | `/regions/:id` | 409 `REGION_IN_USE` while any non-deleted location has this `region_id`. |

### 2.3 Error codes

| Code | HTTP | Rule |
|---|---|---|
| `REGION_NOT_FOUND` | 404 | Unknown id. |
| `REGION_CODE_TAKEN` | 409 | `code` already used by a non-deleted region. |
| `REGION_SCOPE_INVALID` | 422 | `scope` not `DOMESTIC`/`INTERNATIONAL`. |
| `REGION_HEAD_NOT_FOUND` | 422 | `head_employee_id` is not an existing employee. |
| `REGION_IN_USE` | 409 | Delete while branches reference it. |
| `LOCATION_REGION_NOT_FOUND` | 422 | Location create/update with an unknown `region_id`. |

### 2.4 Locations

- `GET /locations` and `GET /locations/:id` add `region_id` and `region_name`.
- `POST /locations` and `PUT /locations/:id` accept `region_id` (`null` clears it).
- `GET /locations?region_id=<uuid>` filters by region.

### 2.5 Reference data

`/api/v1/reference/...` (already implemented in master-service) is added to Kong so the location form can use it.

## 3. Location bug fixes (master-service + frontend)

1. **Coordinates erased on edit.** `PUT /locations/:id` keeps the stored `latitude`/`longitude` when the request omits them; the frontend sends them.
2. **Short city names rejected.** A city name that matches exactly one regency of the chosen province after adding "Kota " or "Kabupaten " (e.g. "Surabaya" → "Kota Surabaya") is accepted and stored in its canonical form. An ambiguous name (e.g. "Bandung": Kota and Kabupaten) is rejected with a message naming the candidates.

## 4. Audit-service (PKAT / RKA)

`AnnualAuditActivity` (JSON in `audit_annuals.activities`, no SQL migration) gains:

| Field | JSON | Notes |
|---|---|---|
| RegionIDs | `regionIds` | `[]string`, optional, de-duplicated. Each must be an existing, active region in master-service, else 422 `PKAT_REGION_NOT_FOUND`. |
| RegionNames | `regionNames` | `[]string`, server-written display snapshot, same order as `regionIds`. |

- 503 `PKAT_REGION_MASTER_UNAVAILABLE` when master-service cannot be asked. 422 details: `{"field":"regionIds","row":<1-based>,"regionId":"..."}`.
- A region the row already holds keeps its stored name without a lookup (even if since deactivated). A PUT row without the `regionIds` key keeps its regions; `[]` clears them. GET returns `[]`, never null.

The RKA form view (`services/activity_plan_form`) and the annual-activity-options picker expose the PKAT row's `regionIds` and `regionNames` on each row, like the other live PKAT values. Region head and branches are not copied into audit-service: the frontend reads them from `GET /regions/:id`.

## 5. Tenant provisioning (Site Generator)

- `POST /jobs` body (see [provisioning-job-contract.md](provisioning-job-contract.md)) gains `region_preset`: `none` (default) | `domestic` | `international` | `mixed`.
- The provisioner passes `--region-preset <preset>` to `scripts/onboard-tenant.sh`. In step 4 (migrate) the script runs `./master seed-regions --preset <preset>` in the tenant's master-service container when the preset is not `none`. If the image's `./master --help` does not list `seed-regions`, the step logs a warning and continues.
- `./master seed-regions --preset <p>`: idempotent by `code` (existing codes are left untouched), exits non-zero on an unknown preset, logs how many regions were created.

| Preset | Regions |
|---|---|
| `domestic` | Indonesian regions, e.g. Jakarta, Bandung, Semarang, Surabaya, Denpasar, Medan, Palembang, Balikpapan, Makassar, Manado, Jayapura (`DOMESTIC`) |
| `international` | Asia Tenggara, Asia Timur, Asia Selatan, Asia Tengah, Timur Tengah, Eropa, Amerika, Afrika, Oseania (`INTERNATIONAL`) |
| `mixed` | Both lists |

The demo seeder (`--with-demo-data`) also seeds the domestic list and assigns the seeded locations to their region.

## 6. Frontend

- **Master → Region** page (`/master/region`): list, search, scope filter, create/edit/delete (writers only, `useRbac().canWriteMasterData`), detail with head and branches. Menu entry next to Location.
- **Location form:** region picker (`region_id`), sends `latitude`/`longitude`; list shows the region.
- **PKAT form:** multi-select of active regions per activity row.
- **RKA (activity plan):** per row, a region panel: name, head and branch list of each region (from `GET /regions/:id`).
- **Site Generator:** region preset select (default `none`).
- Shared code: `types/master.ts` (`Region`, `RegionBranch`, `RegionScope`, request types) and `composables/useRegionApi.ts` (`getRegions(query?)`, `getRegion(id)`, `createRegion(body)`, `updateRegion(id, body)`, `deleteRegion(id)`).
- i18n: `masterData.region.*` (Master Region and location form), `annualAudit.region.*` and `auditActivityPlan.region.*` (PKAT and RKA), `siteGenerator.regionPreset.*`; both `en` and `id`.

## 7. Work split

| Track | Owner | Scope |
|---|---|---|
| A | backend (master-service) | 1, 2.1–2.4, 3 (backend), `seed-regions` command and demo seed |
| B | backend-2 (audit-service) | 4 |
| C | frontend | Master Region page, location form, shared types and `useRegionApi` |
| D | frontend-2 | PKAT form, RKA region panel, Site Generator preset |
| E | devops | Kong routes (2.2, 2.5) dev and prod, provisioner, `onboard-tenant.sh`, provisioning contract doc |

## 8. Deferred

- Auditable Entities: regions as an entity source (risk-service `controllers/audit_universe_controller.go`) — separate review.
- Kafka `region.events` and refreshing `regionNames` snapshots on rename.
- Region filters in Risk Profile, RCM, heat map and ICA.
