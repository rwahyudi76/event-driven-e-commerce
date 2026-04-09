import { NextRequest, NextResponse } from 'next/server';

/**
 * POST /api/board-cards
 * Writes finding cards to kan.bn PostgreSQL board for event-driven-ecommerce
 * Board: http://localhost:3000/boards/0oxq4wgli20e (ID: 5)
 */

const KAN_DB = 'postgresql://kan:kan123@localhost:5432/kan';
const BOARD_ID = 5;

function generatePublicId(): string {
  return ('ed' + Math.random().toString(36).slice(2) + Math.random().toString(36).slice(2)).slice(0, 12);
}

export async function POST(req: NextRequest) {
  try {
    const { issues } = await req.json();
    if (!Array.isArray(issues) || issues.length === 0) {
      return NextResponse.json({ error: 'No issues provided' }, { status: 400 });
    }

    // Dynamic import pg
    const { Pool } = await import('pg');
    const pool = new Pool({ connectionString: KAN_DB });
    const client = await pool.connect();

    try {
      // Find the Audit Findings list (or Test Scenarios or first available)
      const listRes = await client.query(
        `SELECT id, name FROM list WHERE "boardId" = $1 AND "deletedAt" IS NULL ORDER BY index`,
        [BOARD_ID]
      );

      let targetListId: number | null = null;
      for (const row of listRes.rows) {
        if (row.name.toLowerCase().includes('audit') || row.name.toLowerCase().includes('finding')) {
          targetListId = row.id;
          break;
        }
      }
      if (!targetListId && listRes.rows.length > 0) {
        // Fallback to last list before Done
        for (const row of listRes.rows) {
          if (!row.name.toLowerCase().includes('done')) {
            targetListId = row.id;
          }
        }
      }
      if (!targetListId) {
        return NextResponse.json({ error: 'No suitable list found on board' }, { status: 500 });
      }

      // Get current max index
      const maxIdx = await client.query(
        `SELECT COALESCE(MAX(index), -1) as max_idx FROM card WHERE "listId" = $1 AND "deletedAt" IS NULL`,
        [targetListId]
      );
      let nextIndex = (maxIdx.rows[0]?.max_idx ?? -1) + 1;

      let created = 0;
      for (const issue of issues) {
        const title = `[BUG][P2] ${issue.message || issue.title || 'Untitled issue'}`.substring(0, 200);

        // Deduplicate by title
        const existing = await client.query(
          `SELECT id FROM card WHERE "listId" = $1 AND title = $2 AND "deletedAt" IS NULL`,
          [targetListId, title]
        );
        if (existing.rows.length > 0) continue;

        const publicId = generatePublicId();
        const description = [
          `**Description**: ${issue.message || 'Issue detected by AI Assistant'}`,
          `**Hypothesis**: This may indicate an incomplete implementation or missing handler.`,
          `**Impact**: User experience degradation or broken functionality.`,
          `**Responsible Role**: Frontend Developer / QA`,
          `**Acceptance Criteria**:`,
          `- [ ] Issue resolved and verified`,
          `- [ ] No regression introduced`,
          `**Scope**: ${issue.source || 'Web application'}`,
        ].join('\n\n');

        await client.query(
          `INSERT INTO card ("publicId", title, description, index, "listId") VALUES ($1, $2, $3, $4, $5)`,
          [publicId, title, description, nextIndex, targetListId]
        );
        nextIndex++;
        created++;
      }

      return NextResponse.json({ success: true, created, board: 'http://localhost:3000/boards/0oxq4wgli20e' });
    } finally {
      client.release();
      await pool.end();
    }
  } catch (error) {
    console.error('Board write error:', error);
    return NextResponse.json({ error: 'Failed to write cards' }, { status: 500 });
  }
}
