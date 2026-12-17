-- name: UpsertAnswerKeyExtraction :one
with upserted as (
  insert into public.answer_keys (exam_id, teacher_id, image_paths, extraction_status)
  values ($1, $2, $3, 'processing')
  on conflict (exam_id) do update
  set image_paths = excluded.image_paths,
      extraction_status = 'processing',
      input_method = 'ai',
      error_code = null,
      attempts = 0,
      locked_until = null,
      extracted = null,
      confirmed = null,
      confirmed_at = null,
      model = null,
      prompt_version = null,
      updated_at = now()
  where public.answer_keys.teacher_id = excluded.teacher_id
    and public.answer_keys.extraction_status <> 'processing'
  returning *
),
reset_exam as (
  update public.exams e
  set status = 'draft'
  from upserted u
  where e.id = u.exam_id
    and e.teacher_id = u.teacher_id
    and e.status <> 'archived'
  returning e.id
)
select upserted.*, e.status as exam_status
from upserted
join public.exams e on e.id = upserted.exam_id and e.teacher_id = upserted.teacher_id;

-- name: RetryAnswerKeyExtraction :one
with retried as (
  update public.answer_keys ak
  set extraction_status = 'processing',
      input_method = 'ai',
      error_code = null,
      attempts = 0,
      locked_until = null,
      extracted = null,
      model = null,
      prompt_version = null,
      updated_at = now()
  where ak.exam_id = $1
    and ak.teacher_id = $2
    and ak.extraction_status = 'failed'
    and ak.input_method = 'ai'
    and coalesce(array_length(ak.image_paths, 1), 0) > 0
  returning *
),
reset_exam as (
  update public.exams e
  set status = case when r.confirmed is null then 'draft' else e.status end
  from retried r
  where e.id = r.exam_id
    and e.teacher_id = r.teacher_id
    and e.status <> 'archived'
  returning e.id
)
select retried.*, e.status as exam_status
from retried
join public.exams e on e.id = retried.exam_id and e.teacher_id = retried.teacher_id;

-- name: SaveManualAnswerKey :one
with manual_key as (
  insert into public.answer_keys (exam_id, teacher_id, confirmed, confirmed_at, input_method)
  values ($1, $2, $3::jsonb, now(), 'manual')
  on conflict (exam_id) do update
  set confirmed = excluded.confirmed,
      confirmed_at = now(),
      input_method = 'manual',
      error_code = null,
      updated_at = now()
  where public.answer_keys.teacher_id = excluded.teacher_id
    and public.answer_keys.extraction_status <> 'processing'
  returning *
),
updated_exam as (
  update public.exams e
  set status = 'key_confirmed'
  from manual_key m
  where e.id = m.exam_id
    and e.teacher_id = m.teacher_id
    and e.status <> 'archived'
  returning e.id
)
select manual_key.*, e.status as exam_status
from manual_key
join public.exams e on e.id = manual_key.exam_id and e.teacher_id = manual_key.teacher_id;

-- name: GetAnswerKey :one
select ak.*, e.status as exam_status
from public.answer_keys ak
join public.exams e on e.id = ak.exam_id and ak.teacher_id = e.teacher_id
where ak.exam_id = $1
  and ak.teacher_id = $2;

-- name: ConfirmAnswerKey :one
with confirmed_key as (
  update public.answer_keys ak
  set confirmed = $3::jsonb,
      confirmed_at = now(),
      input_method = 'ai'
  where ak.exam_id = $1
    and ak.teacher_id = $2
    and ak.extraction_status = 'done'
    and ak.extracted is not null
  returning *
),
updated_exam as (
  update public.exams e
  set status = 'key_confirmed'
  from confirmed_key c
  where e.id = c.exam_id
    and e.teacher_id = c.teacher_id
    and e.status <> 'archived'
  returning e.id
)
select confirmed_key.*, e.status as exam_status
from confirmed_key
join public.exams e on e.id = confirmed_key.exam_id and e.teacher_id = confirmed_key.teacher_id;

-- name: ClaimAnswerKeyExtraction :one
with candidate as (
  select ak.id
  from public.answer_keys ak
  where ak.extraction_status = 'processing'
    and (ak.locked_until is null or ak.locked_until <= now())
  order by ak.updated_at, ak.id
  for update skip locked
  limit 1
)
update public.answer_keys ak
set locked_until = now() + (sqlc.arg(lease_seconds)::int * interval '1 second'),
    attempts = ak.attempts + 1
from candidate
where ak.id = candidate.id
returning ak.*;

-- name: CompleteAnswerKeyExtraction :one
with completed as (
  update public.answer_keys ak
  set extraction_status = 'done',
      input_method = 'ai',
      error_code = null,
      locked_until = null,
      extracted = $3::jsonb,
      confirmed = null,
      confirmed_at = null,
      model = $4,
      prompt_version = $5
  where ak.id = $1
    and ak.teacher_id = $2
    and ak.extraction_status = 'processing'
    and ak.attempts = $6
  returning *
),
updated_exam as (
  update public.exams e
  set status = 'key_review'
  from completed c
  where e.id = c.exam_id
    and e.teacher_id = c.teacher_id
    and e.status <> 'archived'
  returning e.id
)
select completed.*, e.status as exam_status
from completed
join public.exams e on e.id = completed.exam_id and e.teacher_id = completed.teacher_id;

-- name: FailAnswerKeyExtraction :one
with failed as (
  update public.answer_keys ak
  set extraction_status = 'failed',
      error_code = $3,
      locked_until = null
  where ak.id = $1
    and ak.teacher_id = $2
    and ak.extraction_status = 'processing'
    and ak.attempts = $4
  returning *
),
restored_exam as (
  update public.exams e
  set status = case
    when f.confirmed is not null then 'key_confirmed'
    when f.extracted is not null then 'key_review'
    else 'draft'
  end
  from failed f
  where e.id = f.exam_id
    and e.teacher_id = f.teacher_id
    and e.status <> 'archived'
  returning e.id
)
select failed.* from failed;
