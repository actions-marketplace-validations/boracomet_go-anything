-- The fixed state every recorded request starts from: three users (passwords jakejake,
-- janejane, bobbobbob), three articles with tags, two comments, a favorite and a follow.
INSERT INTO users (id, username, email, password, bio, image, created_at, updated_at) VALUES
  ('0191d6a0-0000-7000-8000-000000000001', 'jake', 'jake@jake.jake', '$2y$10$wv.rfSotPVvvW4Sj.Wi.ju9TdtAs1uzomgykjT3euUQHMWtWBJr0y', 'I work at statefarm', 'https://i.stack.imgur.com/xHWG8.jpg', '2024-09-11 10:00:00', '2024-09-11 10:00:00'),
  ('0191d6a0-0000-7000-8000-000000000002', 'jane', 'jane@example.com', '$2y$10$mExLi5PAdRb1JHlNFadWqebzdW50rpAOaEwD8bD.nLtTjPHoId0ou', NULL, NULL, '2024-09-11 10:01:00', '2024-09-11 10:01:00'),
  ('0191d6a0-0000-7000-8000-000000000003', 'bob', 'bob@example.com', '$2y$10$fBPDVWkhTDvipsM.o0cKruYBnGSsF6n5gcCCqqoTN4ay/2QaCGAoG', 'Builder', NULL, '2024-09-11 10:02:00', '2024-09-11 10:02:00');
INSERT INTO articles (slug, title, description, body, created_at, updated_at, author_id) VALUES
  ('how-to-train-your-dragon', 'How to train your dragon', 'Ever wonder how?', 'It takes a Jacobian', '2024-09-12 08:00:00', '2024-09-12 08:00:00', '0191d6a0-0000-7000-8000-000000000001'),
  ('dragons-and-dungeons', 'Dragons and dungeons', 'A sequel', 'Bring a torch &amp; a map', '2024-09-13 09:30:00', '2024-09-14 11:00:00', '0191d6a0-0000-7000-8000-000000000001'),
  ('janes-notes', 'Jane''s notes', 'Notes on Go', 'Goroutines are cheap', '2024-09-15 12:00:00', '2024-09-15 12:00:00', '0191d6a0-0000-7000-8000-000000000002');
INSERT INTO tags (slug, name, sort) VALUES
  ('how-to-train-your-dragon', 'dragons', 0), ('how-to-train-your-dragon', 'training', 1),
  ('dragons-and-dungeons', 'dragons', 0), ('dragons-and-dungeons', 'games', 1),
  ('janes-notes', 'go', 0);
INSERT INTO comments (id, body, created_at, updated_at, slug, author_id) VALUES
  ('0191d6a1-0000-7000-8000-00000000c001', 'It takes a Jacobian, really?', '2024-09-12 09:00:00', '2024-09-12 09:00:00', 'how-to-train-your-dragon', '0191d6a0-0000-7000-8000-000000000002'),
  ('0191d6a1-0000-7000-8000-00000000c002', 'Yes.', '2024-09-12 09:05:00', '2024-09-12 09:05:00', 'how-to-train-your-dragon', '0191d6a0-0000-7000-8000-000000000001');
INSERT INTO favorites (slug, user_id) VALUES ('how-to-train-your-dragon', '0191d6a0-0000-7000-8000-000000000002');
INSERT INTO follows (follower_id, followee_id) VALUES ('0191d6a0-0000-7000-8000-000000000002', '0191d6a0-0000-7000-8000-000000000001');
