-- name: CreateSubmission :one
insert into public.submissions (
  exam_id, teacher_id, upload_id, student_name, absen, class_name, image_paths, status
)
values ($1, $2, $3, $4, $5, $6, $7, 'processing')
on conflict (teacher_id, upload_id) do nothing
returning *;

-- name: GetSubmissionIDByUploadID :one
select id
from public.submissions
where teacher_id = $1
  and upload_id = $2;

-- name: GetSubmission :one
select
  s.id,
  s.exam_id,
  s.teacher_id,
  s.upload_id,
  s.student_name,
  s.absen,
  s.class_name,
  s.image_paths,
  s.status,
  s.error_code,
  s.attempts,
  s.locked_until,
  s.created_at,
  s.updated_at,
  e.status as exam_status,
  sr.id as result_id,
  sr.submission_id as result_submission_id,
  sr.teacher_id as result_teacher_id,
  sr.extracted as result_extracted,
  sr.ai_result as result_ai_result,
  sr.final_result as result_final_result,
  sr.ai_total_centipoints as result_ai_total_centipoints,
  sr.final_total_centipoints as result_final_total_centipoints,
  sr.max_centipoints as result_max_centipoints,
  sr.model as result_model,
  sr.prompt_version as result_prompt_version,
  sr.finalized_at as result_finalized_at,
  sr.created_at as result_created_at,
  sr.updated_at as result_updated_at
from public.submissions s
join public.exams e on e.id = s.exam_id and e.teacher_id = s.teacher_id
left join public.submission_results sr
  on sr.submission_id = s.id and sr.teacher_id = s.teacher_id
where s.id = $1
  and s.teacher_id = $2;

-- name: ListSubmissions :many
select
  s.id,
  s.exam_id,
  s.teacher_id,
  s.upload_id,
  s.student_name,
  s.absen,
  s.class_name,
  s.image_paths,
  s.status,
  s.error_code,
  s.attempts,
  s.locked_until,
  s.created_at,
  s.updated_at,
  e.status as exam_status,
  sr.id as result_id,
  sr.submission_id as result_submission_id,
  sr.teacher_id as result_teacher_id,
  sr.extracted as result_extracted,
  sr.ai_result as result_ai_result,
  sr.final_result as result_final_result,
  sr.ai_total_centipoints as result_ai_total_centipoints,
  sr.final_total_centipoints as result_final_total_centipoints,
  sr.max_centipoints as result_max_centipoints,
  sr.model as result_model,
  sr.prompt_version as result_prompt_version,
  sr.finalized_at as result_finalized_at,
  sr.created_at as result_created_at,
  sr.updated_at as result_updated_at
from public.submissions s
join public.exams e on e.id = s.exam_id and e.teacher_id = s.teacher_id
left join public.submission_results sr
  on sr.submission_id = s.id and sr.teacher_id = s.teacher_id
where s.exam_id = $1
  and s.teacher_id = $2
  and (sqlc.narg(status)::text is null or s.status = sqlc.narg(status)::text)
order by s.created_at desc, s.id
limit $3
offset $4;

-- name: UpdateSubmissionStudent :one
update public.submissions
set student_name = $3,
    absen = $4,
    class_name = $5
where id = $1
  and teacher_id = $2
returning *;

-- name: FinalizeSubmission :one
with finalized as (
  update public.submissions s
  set status = 'graded'
  where s.id = $1
    and s.teacher_id = $2
    and s.status in ('review_needed', 'graded')
  returning s.id, s.teacher_id
)
update public.submission_results sr
set final_result = $3,
    final_total_centipoints = $4,
    finalized_at = now()
from finalized f
where sr.submission_id = f.id
  and sr.teacher_id = f.teacher_id
returning sr.*;

-- name: ClaimSubmission :one
with candidate as (
  select s.id
  from public.submissions s
  where s.status = 'processing'
    and (s.locked_until is null or s.locked_until <= now())
  order by s.updated_at, s.id
  for update skip locked
  limit 1
)
update public.submissions s
set locked_until = now() + (sqlc.arg(lease_seconds)::int * interval '1 second'),
    attempts = s.attempts + 1
from candidate
where s.id = candidate.id
returning s.*;

-- name: CompleteSubmission :one
with completed as (
  update public.submissions s
  set status = sqlc.arg(status)::text,
      error_code = null,
      locked_until = null,
      student_name = coalesce(s.student_name, sqlc.narg(student_name)::text),
      absen = coalesce(s.absen, sqlc.narg(absen)::integer),
      class_name = coalesce(s.class_name, sqlc.narg(class_name)::text)
  where s.id = sqlc.arg(id)
    and s.teacher_id = sqlc.arg(teacher_id)
    and s.status = 'processing'
  returning s.*
),
saved as (
  insert into public.submission_results (
    submission_id, teacher_id, extracted, ai_result, final_result,
    ai_total_centipoints, final_total_centipoints, max_centipoints,
    model, prompt_version, finalized_at
  )
  select c.id,
         c.teacher_id,
         sqlc.arg(extracted),
         sqlc.arg(ai_result),
         null,
         sqlc.arg(ai_total_centipoints),
         null,
         sqlc.arg(max_centipoints),
         sqlc.narg(model)::text,
         sqlc.narg(prompt_version)::text,
         null
  from completed c
  on conflict (submission_id) do update
  set extracted = excluded.extracted,
      ai_result = excluded.ai_result,
      final_result = null,
      final_total_centipoints = null,
      finalized_at = null,
      ai_total_centipoints = excluded.ai_total_centipoints,
      max_centipoints = excluded.max_centipoints,
      model = excluded.model,
      prompt_version = excluded.prompt_version
  returning submission_id
)
select completed.id
from completed
join saved on saved.submission_id = completed.id;

-- name: FailSubmission :one
update public.submissions
set status = 'failed',
    error_code = $3,
    locked_until = null
where id = $1
  and teacher_id = $2
  and status = 'processing'
returning *;

-- name: RescheduleSubmission :one
update public.submissions
set locked_until = now() + (sqlc.arg(delay_ms)::bigint * interval '1 millisecond')
where id = sqlc.arg(id)
  and teacher_id = sqlc.arg(teacher_id)
  and status = 'processing'
returning *;

-- name: RetrySubmission :one
update public.submissions
set status = 'processing',
    error_code = null,
    attempts = 0,
    locked_until = null
where id = $1
  and teacher_id = $2
  and status = 'failed'
returning *;
