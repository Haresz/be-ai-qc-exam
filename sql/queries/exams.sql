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
