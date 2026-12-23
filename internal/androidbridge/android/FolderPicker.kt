package dev.mygo

import android.app.Activity
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.provider.DocumentsContract as Documents
import android.util.Base64
import java.io.ByteArrayOutputStream
import java.util.UUID
import java.util.concurrent.Executors
import org.json.JSONArray
import org.json.JSONObject

/** Opens Android's folder picker on the phone. Only the local user can choose a sharing root. */
class AndroFuseFolderPicker : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (savedInstanceState == null) {
            val pick = Intent(Intent.ACTION_OPEN_DOCUMENT_TREE).addFlags(READ or Intent.FLAG_GRANT_PERSISTABLE_URI_PERMISSION)
            try { startActivityForResult(pick, 1) } catch (_: Exception) { finish() }
        }
    }

    @Deprecated("Activity result for a single system picker")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        val tree = data?.data
        if (requestCode == 1 && resultCode == RESULT_OK && tree != null && Documents.isTreeUri(tree) && data.flags and READ != 0) {
            synchronized(lock) {
                if (intent.getLongExtra("selection", -1L) == selection) {
                    runCatching {
                        val id = Documents.getTreeDocumentId(tree)
                        val previous = root
                        contentResolver.takePersistableUriPermission(tree, READ)
                        if (previous != null && previous != tree) release(this, previous)
                        entries.clear()
                        handles.clear()
                        root = tree
                        entries[""] = Entry(id, true)
                    }
                }
            }
        }
        finish()
    }

    companion object {
        private const val READ = Intent.FLAG_GRANT_READ_URI_PERMISSION
        private var selection = 0L
        private data class Entry(val id: String, val directory: Boolean)
        private val lock = Any()
        private val worker = Executors.newSingleThreadExecutor()
        private var root: Uri? = null
        private val entries = mutableMapOf<String, Entry>()
        private val handles = mutableMapOf<Entry, String>()

        /** Invalidate pending picker results when the phone revokes sharing. */
        fun choose(ctx: Context) {
            val request = synchronized(lock) { ++selection }
            ctx.startActivity(Intent(ctx, AndroFuseFolderPicker::class.java)
                .putExtra("selection", request).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        }

        /** A provider may have revoked this grant independently. */
        private fun release(ctx: Context, tree: Uri) {
            runCatching { ctx.contentResolver.releasePersistableUriPermission(tree, READ) }
        }

        /** Only the folder picker retains tree grants. Never restore a selection across processes. */
        fun clear(ctx: Context, startup: Boolean = false) = synchronized(lock) {
            if (startup && (root != null || selection != 0L)) return@synchronized
            selection++
            root = null
            entries.clear()
            handles.clear()
            ctx.contentResolver.persistedUriPermissions.filter { it.isReadPermission && Documents.isTreeUri(it.uri) }
                .forEach { release(ctx, it.uri) }
        }

        /** Resolve only locally issued handles. Recheck selection before returning any content. */
        fun handle(ctx: Context, method: String, args: JSONObject, reply: PluginReply) {
            worker.execute {
                try {
                    val handle = args.optString("handle")
                    val (tree, entry) = synchronized(lock) { requireNotNull(root) to requireNotNull(entries[handle]) }
                    val value = if (method == "folderList" && entry.directory) children(ctx, tree, entry)
                        else { require(method == "folderRead" && !entry.directory); read(ctx, tree, entry) }
                    synchronized(lock) { require(root === tree && entries[handle] == entry) }
                    reply.success(value)
                } catch (_: Exception) {
                    reply.failure(PluginFailure("unavailable", "Select a shared folder on the phone"))
                }
            }
        }

        /** A child comes only from the provider's enumeration of an authorized parent. */
        private fun children(ctx: Context, tree: Uri, entry: Entry): JSONArray {
            val uri = Documents.buildChildDocumentsUriUsingTree(tree, entry.id)
            val columns = arrayOf(Documents.Document.COLUMN_DOCUMENT_ID, Documents.Document.COLUMN_DISPLAY_NAME,
                Documents.Document.COLUMN_MIME_TYPE, Documents.Document.COLUMN_SIZE, Documents.Document.COLUMN_LAST_MODIFIED)
            val result = JSONArray()
            requireNotNull(ctx.contentResolver.query(uri, columns, null, null, null)).use { cursor ->
                while (result.length() < 512 && cursor.moveToNext()) {
                    val name = cursor.getString(1) ?: continue
                    val child = Entry(cursor.getString(0), cursor.getString(2) == Documents.Document.MIME_TYPE_DIR)
                    val handle = synchronized(lock) {
                        require(root === tree)
                        handles.getOrPut(child) {
                            require(entries.size < 8192)
                            UUID.randomUUID().toString().also { entries[it] = child }
                        }
                    }
                    result.put(JSONObject().put("name", name.take(255)).put("handle", handle)
                        .put("folder", child.directory).put("size", cursor.getLong(3)).put("modified", cursor.getLong(4) / 1000))
                }
            }
            return result
        }

        /** Enforce the same bounded download size even for providers that report no length. */
        private fun read(ctx: Context, tree: Uri, entry: Entry): String {
            val uri = Documents.buildDocumentUriUsingTree(tree, entry.id)
            val output = ByteArrayOutputStream()
            requireNotNull(ctx.contentResolver.openInputStream(uri)).use { input ->
                val buf = ByteArray(65536)
                while (true) {
                    val count = input.read(buf)
                    if (count < 0) break
                    require(count > 0 && output.size() + count <= 16 * 1024 * 1024)
                    output.write(buf, 0, count)
                }
            }
            return Base64.encodeToString(output.toByteArray(), Base64.NO_WRAP)
        }
    }
}
