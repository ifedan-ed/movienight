package com.example.movienight.tv.ui

import com.example.movienight.tv.api.CollectionTile
import com.example.movienight.tv.api.ListMembership
import com.example.movienight.tv.api.ListSummary
import com.example.movienight.tv.api.Lists
import com.example.movienight.tv.api.ListsForTitle
import com.example.movienight.tv.api.Page
import com.example.movienight.tv.api.readJson
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test

/** Add to list, Favorite's neighbours, and the whole-collection grids. */
class ListsTest {
    @Test fun theServersListsForATitleAreRead() {
        val l = readJson<ListsForTitle>("""{"lists":[{"id":4,"name":"Rainy Sunday","in_list":true,"source":"own"},{"id":9,"name":"Later","in_list":false,"source":"own"}]}""")
        assertEquals(listOf(ListMembership(4, "Rainy Sunday", true, "own"), ListMembership(9, "Later", false, "own")), l.lists)
    }

    @Test fun aCheckFlipsOnlyItsOwnList() {
        val l = listOf(ListMembership(4, "A", true), ListMembership(9, "B", false))
        assertEquals(listOf(ListMembership(4, "A", true), ListMembership(9, "B", true)), l.marked(9, true))
        assertEquals(listOf(ListMembership(4, "A", false), ListMembership(9, "B", false)), l.marked(4, false))
        assertEquals(l, l.marked(77, true))
    }

    @Test fun aNewListNeedsAName() {
        assertNotNull(listNameProblem(""))
        assertNotNull(listNameProblem("   "))
        assertNotNull(listNameProblem("x".repeat(LIST_NAME_MAX + 1)))
        assertNull(listNameProblem("Rainy Sunday films"))
        assertNull(listNameProblem("x".repeat(LIST_NAME_MAX)))
    }

    /** A collection's, a list's and the requests' pages read as one Page. */
    @Test fun everyCollectionPageReadsAsAPage() {
        val card = """{"key":"movie:1","media_type":"movie","tmdb_id":1,"title":"A"}"""
        val collection = readJson<Page>("""{"name":"Watchlist","count":30,"items":[$card],"more":true,"page":1}""")
        assertEquals(1, collection.items.size)
        assertEquals(true, collection.more)
        val list = readJson<Page>("""{"id":4,"name":"L","kind":"own","items":[$card],"more":false,"page":2,"count":1}""")
        assertEquals(false, list.more)
    }

    @Test fun aGridScreenIsSavedLikeTheOthers() {
        val s = SavedNav(1L, "s", "u", "t", null, listOf(Entry(Screen.Main(Tab.Lists)), Entry(Screen.Grid("list", "Rainy Sunday", 4), Place(focus = "grid|movie:1", col = 37))))
        val back = SavedNav.decode(s.encode())!!.usable(1L, "s", "u", "t", null)!!
        assertEquals(Screen.Grid("list", "Rainy Sunday", 4), back[1].screen)
        assertEquals(37, back[1].place.col)
    }

    /** My lists: every list, not the first 20; known-empty ones left out without a call. */
    @Test fun everyListGetsARow() {
        val many = (1..57).map { ListSummary(it, "List $it", group = if (it % 3 == 0) "mine" else "shared", count = 4) }
        val rows = listRows(Lists(many, CollectionTile(3), CollectionTile(0), CollectionTile(1)))
        assertEquals(listOf("watchlist", "ratings"), rows.take(2).map { it.id })
        assertEquals(2 + 57, rows.size)
        // Theirs first.
        assertEquals((1..57).filter { it % 3 == 0 }.map { "list-$it" }, rows.drop(2).take(19).map { it.id })
        assertEquals(Screen.Grid("list", "List 3", 3), rows[2].open)
    }

    @Test fun listOrderIsMineStarredPinnedRest() {
        val l = listOf(ListSummary(1, "rest", "shared"), ListSummary(2, "pinned", "mdblist", pinned = true),
            ListSummary(3, "starred", "shared", starred = true), ListSummary(4, "mine", "mine"),
            ListSummary(5, "empty", "mine", count = 0), ListSummary(6, "smart", "mine", count = null))
        assertEquals(listOf("mine", "smart", "starred", "pinned", "rest"), listRows(Lists(l)).drop(3).map { it.title })
    }

    @Test fun anOlderServerWithoutCountsShowsAllThree() {
        assertEquals(listOf("watchlist", "favorites", "ratings"), listRows(readJson<Lists>("""{"lists":[]}""")).map { it.id })
    }

    @Test fun theRowsComingIntoViewAreAskedForWithTheNextTwo() {
        assertEquals(0..2, prefetchRange(0, 59))
        assertEquals(57..58, prefetchRange(57, 59))
        assertEquals(0..0, prefetchRange(0, 1))
    }
}
