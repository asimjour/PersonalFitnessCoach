-- +goose Up
INSERT INTO exercises (name, muscle_group, equipment, description, owner_coach_id) VALUES
  -- Squat variants (10)
  ('Back Squat', 'quads', 'barbell', 'Barbell resting across the upper back, squatting to parallel or below.', NULL),
  ('Front Squat', 'quads', 'barbell', 'Barbell held in the front rack position to emphasize upright torso and quads.', NULL),
  ('Goblet Squat', 'quads', 'dumbbell', 'Squat holding a dumbbell or kettlebell at chest height.', NULL),
  ('Bulgarian Split Squat', 'quads', 'dumbbell', 'Single-leg squat with the rear foot elevated on a bench.', NULL),
  ('Pause Back Squat', 'quads', 'barbell', 'Back squat with a controlled two-second pause at the bottom.', NULL),
  ('Box Squat', 'glutes', 'barbell', 'Squat to a box to reinforce depth consistency and hip drive.', NULL),
  ('Hack Squat', 'quads', 'machine', 'Machine-guided squat targeting knee flexion and quadriceps.', NULL),
  ('Leg Press', 'quads', 'machine', 'Seated sled press for lower-body strength with reduced spinal loading.', NULL),
  ('Walking Lunge', 'quads', 'dumbbell', 'Alternating forward lunges covering distance with upright posture.', NULL),
  ('Step-Up', 'glutes', 'dumbbell', 'Controlled single-leg drive onto a sturdy box or bench.', NULL),

  -- Hinges & posterior chain (10)
  ('Conventional Deadlift', 'posterior_chain', 'barbell', 'Barbell pulled from the floor with feet inside hands.', NULL),
  ('Sumo Deadlift', 'posterior_chain', 'barbell', 'Wide-stance deadlift with hands inside knees.', NULL),
  ('Trap Bar Deadlift', 'posterior_chain', 'trap_bar', 'Neutral-grip deadlift standing inside a hexagonal bar.', NULL),
  ('Romanian Deadlift', 'hamstrings', 'barbell', 'Hip hinge lowering the bar along the thighs with soft knees.', NULL),
  ('Single-Leg Romanian Deadlift', 'hamstrings', 'dumbbell', 'Unilateral hip hinge for hamstring strength and balance.', NULL),
  ('Barbell Hip Thrust', 'glutes', 'barbell', 'Upper back on a bench, driving hips into full lockout against a barbell.', NULL),
  ('Kettlebell Swing', 'posterior_chain', 'kettlebell', 'Explosive hip hinge swinging a kettlebell to chest height.', NULL),
  ('Good Morning', 'hamstrings', 'barbell', 'Barbell on upper back with a controlled hip hinge.', NULL),
  ('Back Extension', 'posterior_chain', 'bodyweight', 'Hip and spinal extension performed on a 45-degree bench or GHD.', NULL),
  ('Leg Curl', 'hamstrings', 'machine', 'Seated or lying knee flexion targeting the hamstrings.', NULL),

  -- Presses (10)
  ('Barbell Bench Press', 'chest', 'barbell', 'Flat bench horizontal press lowering the bar to the mid-chest.', NULL),
  ('Incline Barbell Bench Press', 'chest', 'barbell', 'Bench press on a 30-degree incline emphasizing upper chest.', NULL),
  ('Dumbbell Bench Press', 'chest', 'dumbbell', 'Flat bench press using independent dumbbells for full range of motion.', NULL),
  ('Incline Dumbbell Press', 'chest', 'dumbbell', 'Incline press with dumbbells targeting upper chest and anterior delts.', NULL),
  ('Overhead Press', 'shoulders', 'barbell', 'Strict standing barbell press from shoulders to overhead lockout.', NULL),
  ('Seated Dumbbell Shoulder Press', 'shoulders', 'dumbbell', 'Seated vertical press using dumbbells.', NULL),
  ('Push Press', 'shoulders', 'barbell', 'Overhead barbell press initiated with a brief knee dip and drive.', NULL),
  ('Push-Up', 'chest', 'bodyweight', 'Horizontal bodyweight press maintaining a rigid plank.', NULL),
  ('Parallel Bar Dip', 'chest', 'bodyweight', 'Vertical bodyweight press on parallel bars for chest and triceps.', NULL),
  ('Close-Grip Bench Press', 'triceps', 'barbell', 'Bench press with shoulder-width grip emphasizing triceps lockout.', NULL),

  -- Rows & vertical pulls (10)
  ('Barbell Bent-Over Row', 'back', 'barbell', 'Hinged-torso barbell pull to the lower ribs.', NULL),
  ('Pendlay Row', 'back', 'barbell', 'Strict horizontal barbell row pulled from a dead stop on the floor.', NULL),
  ('Single-Arm Dumbbell Row', 'back', 'dumbbell', 'Unilateral row supported on a bench targeting lats and mid-back.', NULL),
  ('Chest-Supported Row', 'back', 'dumbbell', 'Row performed chest-down on an incline bench to minimize momentum.', NULL),
  ('Seated Cable Row', 'back', 'cable', 'Horizontal cable pull focusing on scapular retraction.', NULL),
  ('Inverted Row', 'back', 'bodyweight', 'Bodyweight horizontal pull under a fixed bar or rings.', NULL),
  ('Pull-Up', 'back', 'bodyweight', 'Overhand vertical pull lifting chin over the bar.', NULL),
  ('Chin-Up', 'back', 'bodyweight', 'Underhand vertical pull emphasizing lats and biceps.', NULL),
  ('Lat Pulldown', 'back', 'cable', 'Seated cable vertical pull to the upper chest.', NULL),
  ('Face Pull', 'rear_delts', 'cable', 'High-cable rope pull to eye level with external shoulder rotation.', NULL),

  -- Accessories & isolation (6)
  ('Lateral Raise', 'shoulders', 'dumbbell', 'Controlled arm abduction targeting the lateral deltoids.', NULL),
  ('Barbell Bicep Curl', 'biceps', 'barbell', 'Standing elbow flexion with a straight or EZ bar.', NULL),
  ('Hammer Curl', 'biceps', 'dumbbell', 'Neutral-grip dumbbell curl targeting brachialis and forearms.', NULL),
  ('Cable Tricep Pushdown', 'triceps', 'cable', 'Standing elbow extension on a high pulley.', NULL),
  ('Overhead Tricep Extension', 'triceps', 'dumbbell', 'Elbow extension overhead to load the long head of the triceps.', NULL),
  ('Standing Calf Raise', 'calves', 'machine', 'Full-range ankle plantarflexion with straight knees.', NULL),

  -- Carries & core (8)
  ('Farmer Carry', 'core', 'dumbbell', 'Loaded walk holding heavy weights at the sides with tall posture.', NULL),
  ('Suitcase Carry', 'core', 'kettlebell', 'Single-side loaded walk resisting lateral trunk flexion.', NULL),
  ('Front Plank', 'core', 'bodyweight', 'Isometric forearm hold maintaining neutral spine and braced abs.', NULL),
  ('Side Plank', 'core', 'bodyweight', 'Lateral isometric hold targeting obliques and hip abductors.', NULL),
  ('Dead Bug', 'core', 'bodyweight', 'Supine alternating arm-and-leg extension with lower back pressed down.', NULL),
  ('Pallof Press', 'core', 'cable', 'Anti-rotation cable press held straight out from the chest.', NULL),
  ('Hanging Knee Raise', 'core', 'bodyweight', 'Hanging hip and trunk flexion targeting lower abdominals.', NULL),
  ('Ab Wheel Rollout', 'core', 'ab_wheel', 'Kneeling rollout resisting lumbar extension.', NULL),

  -- Conditioning (6)
  ('Assault Bike Intervals', 'conditioning', 'air_bike', 'High-output intervals on a fan bike.', NULL),
  ('Rowing Ergometer', 'conditioning', 'rower', 'Full-body aerobic or interval rowing on a Concept2 erg.', NULL),
  ('SkiErg', 'conditioning', 'ski_erg', 'Upper-body and core-driven conditioning intervals.', NULL),
  ('Sled Push', 'conditioning', 'sled', 'Heavy or fast prowler pushes for leg drive and conditioning.', NULL),
  ('Jump Rope', 'conditioning', 'jump_rope', 'Rhythmic single-unders or double-unders for footwork and stamina.', NULL),
  ('Treadmill Run', 'conditioning', 'treadmill', 'Steady-state aerobic run or structured speed intervals.', NULL)
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM exercises WHERE owner_coach_id IS NULL;
