package repository

import (
	"context"

	"github.com/InnoMafia/mafia-api/internal/usecase"
	"github.com/jackc/pgx/v5"
)

const newsPageSize = 10
const newsColumns = `SELECT id,title,content,category,published_at,revision
 FROM site_news WHERE workspace=$1 `

func newsPage(rows pgx.Rows, err error) (usecase.NewsPage, error) {
	if err != nil {
		return usecase.NewsPage{}, err
	}
	posts, err := pgx.CollectRows(rows, pgx.RowToStructByPos[usecase.NewsPost])
	if err != nil {
		return usecase.NewsPage{}, err
	}
	return usecase.NewsPage{Posts: posts[:min(len(posts), newsPageSize)], HasMore: len(posts) > newsPageSize}, nil
}

func (d *Database) ListNews(ctx context.Context, w string, offset int32) (usecase.NewsPage, error) {
	return newsPage(d.pool.Query(ctx, newsColumns+`AND published_at<=now()
 ORDER BY published_at DESC,id DESC LIMIT $2 OFFSET $3`, w, newsPageSize+1, offset))
}

func (d *Database) ManageNews(ctx context.Context, w string, cmd usecase.NewsCommand) (usecase.NewsPage, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return usecase.NewsPage{}, err
	}
	defer tx.Rollback(ctx)
	var admin bool
	err = tx.QueryRow(ctx, `SELECT admin FROM accounts WHERE workspace=$1 AND player_id=$2 AND NOT blocked FOR SHARE`, w, usecase.Rights(ctx).ID).Scan(&admin)
	if err == pgx.ErrNoRows || err == nil && !admin {
		return usecase.NewsPage{}, usecase.ErrGameForbidden
	}
	if err != nil {
		return usecase.NewsPage{}, err
	}
	p := cmd.Post
	switch cmd.Action {
	case "list":
	case "delete":
		err = changed(tx.Exec(ctx, "DELETE FROM site_news WHERE workspace=$1 AND id=$2 AND revision=$3", w, p.ID, p.Revision))
	case "publish", "schedule", "draft":
		// Publishing edits preserves the original public date. Drafts have no public date.
		if p.ID == "" {
			_, err = tx.Exec(ctx, `INSERT INTO site_news(workspace,title,content,category,published_at)
     VALUES($1,$2,$3,$4,CASE WHEN $5 THEN now() ELSE $6::timestamptz END)`,
				w, p.Title, p.Body, p.Category, cmd.Action == "publish", p.PublishedAt)
		} else {
			err = changed(tx.Exec(ctx, `UPDATE site_news SET title=$2,content=$3,category=$4,
     published_at=CASE WHEN $5 THEN least(coalesce(published_at,now()),now()) ELSE $6::timestamptz END,
     updated_at=now(),revision=revision+1 WHERE workspace=$1 AND id=$7 AND revision=$8`,
				w, p.Title, p.Body, p.Category, cmd.Action == "publish", p.PublishedAt, p.ID, p.Revision))
		}
	default:
		return usecase.NewsPage{}, usecase.ErrEntry
	}
	if err != nil {
		return usecase.NewsPage{}, err
	}
	page, err := newsPage(tx.Query(ctx, newsColumns+`ORDER BY updated_at DESC,id DESC LIMIT $2 OFFSET $3`, w, newsPageSize+1, cmd.Offset))
	if err != nil {
		return usecase.NewsPage{}, err
	}
	return page, tx.Commit(ctx)
}
