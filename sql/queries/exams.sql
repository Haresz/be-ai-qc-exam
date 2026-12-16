-- name: CreateExam :one
insert into public.exams (teacher_id, title, subject, class_name, status)
values ($1, $2, $3, $4, 'draft')
returning *;

-- name: GetExam :one
select *
from public.exams
where id = $1
  and teacher_id = $2;

-- name: ListExams :many
select *
from public.exams
where teacher_id = $1
  and (sqlc.narg('status')::text is null or status = sqlc.narg('status'))
order by created_at desc, id desc
limit sqlc.arg('limit') offset sqlc.arg('offset');

-- name: UpdateExam :one
update public.exams
set title = $3,
    subject = $4,
    class_name = $5
where id = $1
  and teacher_id = $2
returning *;

-- name: ArchiveExam :one
update public.exams
set status = 'archived'
where id = $1
  and teacher_id = $2
returning *;

-- name: DeleteExam :one
with object_paths as (
  select unnest(ak.image_paths) as path
  from public.answer_keys ak
  where ak.exam_id = sqlc.arg(id)
    and ak.teacher_id = sqlc.arg(teacher_id)
  union all
  select unnest(s.image_paths) as path
  from public.submissions s
  where s.exam_id = sqlc.arg(id)
    and s.teacher_id = sqlc.arg(teacher_id)
),
deleted as (
  delete from public.exams
  where id = sqlc.arg(id)
    and teacher_id = sqlc.arg(teacher_id)
  returning id
)
select coalesce(paths.paths, '{}'::text[])::text[] as paths
from deleted d
left join lateral (
  select array_agg(object_paths.path) as paths from object_paths
) paths on true;
