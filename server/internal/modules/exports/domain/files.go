package domain

import "strings"

// Column is one column of an export file: its header, and what it holds in
// Vietnamese and in English, as the README of the ZIP words it.
type Column struct {
	Name string
	VI   string
	EN   string
}

// File is one CSV of the export, with its columns in order and the two
// sentences that say what it holds.
type File struct {
	Name    string
	VI      string
	EN      string
	Columns []Column
}

// Header lists the column names, the first row of the file.
func (f File) Header() []string {
	header := make([]string, len(f.Columns))
	for i, c := range f.Columns {
		header[i] = c.Name
	}
	return header
}

// The files of an export, by name.
const (
	UsersFile          = "users.csv"
	RolesFile          = "roles.csv"
	ClassesFile        = "classes.csv"
	ClassMembersFile   = "class_members.csv"
	TestsFile          = "tests.csv"
	TestVersionsFile   = "test_versions.csv"
	AssignmentsFile    = "assignments.csv"
	AttemptsFile       = "attempts.csv"
	LeadsFile          = "leads.csv"
	MessagesFile       = "messages_summary.csv"
	WordListsFile      = "word_lists.csv"
	WordsFile          = "words.csv"
	FlashcardsFile     = "flashcard_assignments.csv"
	WordReviewsFile    = "word_reviews.csv"
	PracticeDaysFile   = "practice_days.csv"
	CoursesFile        = "courses.csv"
	CourseUnitsFile    = "course_units.csv"
	CourseLessonsFile  = "course_lessons.csv"
	CourseClassesFile  = "course_classes.csv"
	LessonProgressFile = "lesson_progress.csv"
	LateAnswersFile    = "late_answers.csv"
	AnswersFile        = "answers.csv"
	ReadmeFile         = "README.txt"
	ArchiveContentType = "application/zip"
)

func col(name, vi, en string) Column { return Column{Name: name, VI: vi, EN: en} }

var catalogue = []File{
	{UsersFile, "Mọi tài khoản: học viên, giáo viên và quản trị viên. Không có mật khẩu hay mã bí mật nào.",
		"Every account: students, teachers and admins. It holds no password and no secret.", []Column{
			col("id", "Mã tài khoản", "Account ID"),
			col("email", "Email đăng nhập", "Sign-in email"),
			col("full_name", "Họ và tên", "Full name"),
			col("display_name", "Tên hiển thị, nếu có", "Display name, if set"),
			col("phone", "Số điện thoại, nếu có", "Phone number, if set"),
			col("role_id", "Mã vai trò (roles.csv)", "Role ID (roles.csv)"),
			col("role_name", "Tên vai trò", "Role name"),
			col("disabled_at", "Lúc tài khoản bị vô hiệu hoá; trống nếu đang hoạt động", "When the account was disabled; empty while it is active"),
			col("must_change_password", "Phải đổi mật khẩu ở lần đăng nhập tới", "Must change the password at the next sign-in"),
			col("locale", "Ngôn ngữ đã chọn (vi hoặc en)", "Chosen language (vi or en)"),
			col("time_zone", "Múi giờ đã chọn", "Chosen time zone"),
			col("created_by", "Mã tài khoản đã tạo ra tài khoản này", "ID of the account that created this one"),
			col("created_at", "Lúc tạo tài khoản", "When the account was created"),
			col("last_sign_in_at", "Lần đăng nhập gần nhất", "Latest sign-in"),
			col("last_sign_in_method", "Cách đăng nhập gần nhất (password, google hoặc set_password_link)", "Method of the latest sign-in (password, google or set_password_link)"),
			col("last_active_at", "Lần hoạt động gần nhất", "Latest activity"),
			col("password_changed_at", "Lần đổi mật khẩu gần nhất", "Latest password change"),
		}},
	{RolesFile, "Các vai trò và quyền của từng vai trò.", "The roles and the permissions of each.", []Column{
		col("id", "Mã vai trò", "Role ID"),
		col("builtin_key", "Khoá của vai trò có sẵn (student, teacher, admin, assistant); trống với vai trò tự tạo", "Key of a built-in role (student, teacher, admin, assistant); empty for a custom role"),
		col("name", "Tên vai trò", "Role name"),
		col("description", "Mô tả", "Description"),
		col("permissions", "Các quyền, cách nhau bằng dấu chấm phẩy", "The permissions, separated by semicolons"),
		col("created_at", "Lúc tạo", "When it was created"),
		col("updated_at", "Lần sửa gần nhất", "Latest change"),
	}},
	{ClassesFile, "Các lớp. Mã tham gia lớp không có trong tệp này.", "The classes. Join codes are not in this file.", []Column{
		col("id", "Mã lớp", "Class ID"),
		col("name", "Tên lớp", "Class name"),
		col("description", "Mô tả", "Description"),
		col("teacher_id", "Mã tài khoản của giáo viên phụ trách (users.csv)", "Account ID of the class's teacher (users.csv)"),
		col("teacher_name", "Tên giáo viên phụ trách", "Name of the class's teacher"),
		col("self_join_enabled", "Học viên có thể tự vào lớp bằng mã hay không", "Whether students may join with a code"),
		col("schedule_label", "Lịch học, nếu có", "Schedule, if set"),
		col("room", "Phòng học, nếu có", "Room, if set"),
		col("created_at", "Lúc tạo lớp", "When the class was created"),
		col("updated_at", "Lần sửa gần nhất", "Latest change"),
		col("archived_at", "Lúc lưu trữ lớp; trống nếu lớp đang hoạt động", "When the class was archived; empty while it is active"),
	}},
	{ClassMembersFile, "Học viên của từng lớp.", "The students of each class.", []Column{
		col("class_id", "Mã lớp (classes.csv)", "Class ID (classes.csv)"),
		col("user_id", "Mã tài khoản của học viên (users.csv)", "Account ID of the student (users.csv)"),
		col("joined_via", "Cách vào lớp (join_code hoặc admin)", "How the student joined (join_code or admin)"),
		col("joined_at", "Lúc vào lớp", "When the student joined"),
		col("added_by", "Mã tài khoản đã thêm học viên, nếu có", "ID of the account that added the student, if any"),
	}},
	{TestsFile, "Các bài kiểm tra, kể cả bản nháp và bài đã xoá. Câu hỏi nằm trong từng phiên bản, không nằm trong tệp này.",
		"The tests, drafts and deleted ones included. The questions belong to the versions, not to this file.", []Column{
			col("id", "Mã bài kiểm tra", "Test ID"),
			col("title", "Tiêu đề", "Title"),
			col("description", "Mô tả", "Description"),
			col("status", "Trạng thái (draft, published hoặc archived)", "Status (draft, published or archived)"),
			col("current_version", "Phiên bản đang dùng", "The version in use"),
			col("last_published_version", "Phiên bản phát hành gần nhất", "The latest published version"),
			col("owner_id", "Mã tài khoản của chủ sở hữu (users.csv)", "Account ID of the owner (users.csv)"),
			col("created_by", "Mã tài khoản đã tạo bài", "ID of the account that created the test"),
			col("created_at", "Lúc tạo", "When it was created"),
			col("updated_at", "Lần sửa gần nhất", "Latest change"),
			col("deleted_at", "Lúc xoá; trống nếu chưa xoá", "When it was deleted; empty if it was not"),
		}},
	{TestVersionsFile, "Các phiên bản đã phát hành của từng bài kiểm tra.", "The published versions of each test.", []Column{
		col("id", "Mã phiên bản", "Version ID"),
		col("test_id", "Mã bài kiểm tra (tests.csv)", "Test ID (tests.csv)"),
		col("version", "Số phiên bản", "Version number"),
		col("total_points", "Tổng điểm", "Total points"),
		col("published_at", "Lúc phát hành", "When it was published"),
		col("published_by", "Mã tài khoản đã phát hành", "ID of the account that published it"),
		col("delivery_version", "Kiểu chia phần của bài", "How the paper is delivered"),
		col("change_note", "Ghi chú thay đổi, nếu có", "Change note, if any"),
	}},
	{AssignmentsFile, "Các bài giao và cách mỗi bài được làm và xem lại.", "The assignments, and how each is taken and reviewed.", []Column{
		col("id", "Mã bài giao", "Assignment ID"),
		col("test_id", "Mã bài kiểm tra (tests.csv)", "Test ID (tests.csv)"),
		col("test_version_id", "Mã phiên bản được giao (test_versions.csv)", "ID of the version assigned (test_versions.csv)"),
		col("class_ids", "Mã các lớp được giao, cách nhau bằng dấu chấm phẩy", "IDs of the classes it is assigned to, separated by semicolons"),
		col("student_ids", "Mã các học viên được giao riêng, cách nhau bằng dấu chấm phẩy", "IDs of the students it is assigned to one by one, separated by semicolons"),
		col("opens_at", "Lúc mở", "When it opens"),
		col("closes_at", "Lúc đóng theo lịch", "When it closes as scheduled"),
		col("closed_at", "Lúc đóng thực tế, nếu đóng sớm", "When it was closed, if closed early"),
		col("duration_minutes", "Thời gian làm bài, tính bằng phút", "Time allowed, in minutes"),
		col("max_attempts", "Số lần làm bài tối đa", "Most attempts allowed"),
		col("shuffle_questions", "Có xáo trộn câu hỏi", "Whether questions are shuffled"),
		col("shuffle_options", "Có xáo trộn đáp án", "Whether options are shuffled"),
		col("review_release", "Khi nào học viên được xem lại (on_submit hoặc after_close)", "When students may review (on_submit or after_close)"),
		col("review_show_score", "Cho xem điểm", "Whether the score is shown"),
		col("review_show_correct_answers", "Cho xem đáp án đúng", "Whether correct answers are shown"),
		col("review_show_explanations", "Cho xem lời giải thích", "Whether explanations are shown"),
		col("review_show_class_average", "Cho xem điểm trung bình lớp", "Whether the class average is shown"),
		col("integrity_require_fullscreen", "Yêu cầu toàn màn hình", "Whether full screen is required"),
		col("integrity_block_copy_paste", "Chặn sao chép và dán", "Whether copy and paste are blocked"),
		col("integrity_max_focus_loss", "Số lần rời khỏi bài được phép", "Times a student may leave the test"),
		col("integrity_on_limit_exceeded", "Việc xảy ra khi vượt số lần rời bài (warn, flag hoặc auto_submit)", "What happens past that limit (warn, flag or auto_submit)"),
		col("integrity_min_away_ms", "Thời gian rời bài tối thiểu để được tính, tính bằng mili giây", "Shortest time away that counts, in milliseconds"),
		col("student_note", "Lời nhắn cho học viên, nếu có", "Note to students, if any"),
		col("created_by", "Mã tài khoản đã tạo bài giao", "ID of the account that created it"),
		col("created_at", "Lúc tạo", "When it was created"),
		col("updated_at", "Lần sửa gần nhất", "Latest change"),
		col("published_at", "Lúc phát hành; trống nếu chưa phát hành", "When it was published; empty if it was not"),
		col("gradebook_category", "Loại bài trong Sổ điểm (test hoặc homework)", "Gradebook category (test or homework)"),
		col("gradebook_weight", "Trọng số trong Sổ điểm, từ 0 đến 100", "Gradebook weight, from 0 to 100"),
	}},
	{AttemptsFile, "Các lượt làm bài. Không có phiên làm bài hay mã bí mật nào.", "The attempts. No session and no secret is in it.", []Column{
		col("id", "Mã lượt làm bài", "Attempt ID"),
		col("assignment_id", "Mã bài giao (assignments.csv)", "Assignment ID (assignments.csv)"),
		col("test_version_id", "Mã phiên bản (test_versions.csv)", "Version ID (test_versions.csv)"),
		col("student_id", "Mã tài khoản của học viên (users.csv)", "Account ID of the student (users.csv)"),
		col("attempt_no", "Lần làm thứ mấy của học viên", "The student's attempt number"),
		col("status", "Trạng thái (in_progress, submitted, timed_out, graded hoặc voided)", "Status (in_progress, submitted, timed_out, graded or voided)"),
		col("started_at", "Lúc bắt đầu", "When it started"),
		col("deadline_at", "Hạn nộp bài", "Deadline"),
		col("submitted_at", "Lúc nộp bài", "When it was submitted"),
		col("graded_at", "Lúc chấm xong", "When grading finished"),
		col("score_earned", "Điểm đạt được", "Points earned"),
		col("score_total", "Tổng điểm của bài", "Points available"),
		col("focus_loss_count", "Số lần rời khỏi bài", "Times the student left the test"),
		col("flagged", "Giáo viên cần xem lượt làm bài này", "Whether the attempt is flagged for the teacher's attention"),
		col("void_reason", "Lý do huỷ lượt làm bài, nếu có", "Reason the attempt was voided, if it was"),
		col("teacher_note", "Ghi chú của giáo viên, nếu có", "Teacher's note, if any"),
	}},
	{LeadsFile, "Các yêu cầu tư vấn gửi từ trang giới thiệu, kèm sự đồng ý của người gửi. Mỗi yêu cầu bị xoá sau 12 tháng.",
		"The consultation requests sent from the landing page, with the consent each carried. A request is deleted after 12 months.", []Column{
			col("id", "Mã yêu cầu", "Request ID"),
			col("full_name", "Họ và tên người gửi", "Sender's full name"),
			col("phone", "Số điện thoại, chỉ gồm chữ số", "Phone number, digits only"),
			col("interests", "Các khoá học quan tâm, cách nhau bằng dấu chấm phẩy", "The courses of interest, separated by semicolons"),
			col("course_for", "Học cho ai (self, child hoặc company)", "Who the course is for (self, child or company)"),
			col("call_time", "Nên gọi lúc nào (any, morning, afternoon hoặc evening)", "When to call (any, morning, afternoon or evening)"),
			col("locale", "Ngôn ngữ của trang lúc gửi (vi hoặc en)", "Language of the page when it was sent (vi or en)"),
			col("privacy_notice_version", "Phiên bản thông báo quyền riêng tư mà người gửi đã đồng ý", "Version of the privacy notice the sender agreed to"),
			col("consented_at", "Lúc người gửi đồng ý", "When the sender consented"),
			col("status", "Trạng thái (new, contacted hoặc closed)", "Status (new, contacted or closed)"),
			col("note", "Ghi chú của trung tâm, nếu có", "The centre's note, if any"),
			col("handled_by", "Mã tài khoản đổi trạng thái gần nhất (users.csv)", "ID of the account that last changed the status (users.csv)"),
			col("handled_at", "Lần đổi trạng thái gần nhất", "Latest change of status"),
			col("created_at", "Lúc gửi yêu cầu", "When the request was sent"),
			col("updated_at", "Lần sửa gần nhất", "Latest change"),
		}},
	{MessagesFile, "Mỗi cuộc trò chuyện một dòng: kênh thông báo của một lớp, tin nhắn riêng giữa một nhân viên và một học viên, hoặc tin nhắn giữa hai nhân viên với nhau. Chỉ có số tin nhắn và thời điểm, không có nội dung tin nhắn, tên tệp hay tệp đính kèm nào.",
		"One row per conversation: a class's announcement channel, the direct messages between one staff member and one student, or the messages between two staff members. It holds only counts and times: no message's text, no file's name and no attachment.", []Column{
			col("id", "Mã cuộc trò chuyện", "Conversation ID"),
			col("kind", "Loại (class là kênh thông báo của lớp, direct là tin nhắn riêng với học viên, colleague là tin nhắn giữa hai nhân viên)", "Kind (class for a class's announcement channel, direct for direct messages with a student, colleague for messages between two staff members)"),
			col("class_id", "Mã lớp của kênh thông báo, trống với các loại khác (classes.csv)", "Class ID of an announcement channel, empty for the other kinds (classes.csv)"),
			col("staff_id", "Mã tài khoản của nhân viên trong tin nhắn riêng với học viên, trống với các loại khác (users.csv)", "Account ID of the staff member in direct messages with a student, empty for the other kinds (users.csv)"),
			col("student_id", "Mã tài khoản của học viên trong tin nhắn riêng, trống với các loại khác (users.csv)", "Account ID of the student in direct messages, empty for the other kinds (users.csv)"),
			col("message_count", "Số tin nhắn", "Number of messages"),
			col("first_message_at", "Lúc gửi tin nhắn đầu tiên", "When the first message was sent"),
			col("last_message_at", "Lúc gửi tin nhắn gần nhất", "When the latest message was sent"),
			col("colleague_a_id", "Mã tài khoản của một trong hai nhân viên nhắn tin với nhau, trống với các loại khác (users.csv)", "Account ID of one of the two staff members writing to each other, empty for the other kinds (users.csv)"),
			col("colleague_b_id", "Mã tài khoản của nhân viên còn lại; thứ tự của hai cột không cho biết ai nhắn trước (users.csv)", "Account ID of the other staff member; the order of the two columns does not say who wrote first (users.csv)"),
		}},
	{WordListsFile, "Các danh sách từ của giáo viên.", "The teachers' word lists.", []Column{
		col("id", "Mã danh sách từ", "Word list ID"),
		col("name", "Tên danh sách", "List name"),
		col("level", "Trình độ, nếu có", "Level, if any"),
		col("description", "Mô tả, nếu có", "Description, if any"),
		col("owner_id", "Mã tài khoản sở hữu (users.csv)", "ID of the account that owns it (users.csv)"),
		col("created_by", "Mã tài khoản đã tạo (users.csv)", "ID of the account that created it (users.csv)"),
		col("created_at", "Lúc tạo", "When it was created"),
		col("updated_at", "Lần sửa gần nhất", "Latest change"),
		col("deleted_at", "Lúc xoá; trống nếu chưa xoá", "When it was deleted; empty if it was not"),
	}},
	{WordsFile, "Các từ trong mỗi danh sách, theo thứ tự.", "The words of each list, in order.", []Column{
		col("id", "Mã từ", "Word ID"),
		col("word_list_id", "Mã danh sách từ (word_lists.csv)", "Word list ID (word_lists.csv)"),
		col("position", "Vị trí trong danh sách, bắt đầu từ 0", "Place in the list, from 0"),
		col("term", "Từ hoặc cụm từ", "The word or phrase"),
		col("part_of_speech", "Từ loại, nếu có", "Part of speech, if any"),
		col("meaning", "Nghĩa, nếu có", "Meaning, if any"),
		col("example", "Câu ví dụ, nếu có", "Example sentence, if any"),
		col("has_recording", "Có tệp ghi âm phát âm", "Whether it has a recording"),
		col("created_at", "Lúc tạo", "When it was created"),
		col("updated_at", "Lần sửa gần nhất", "Latest change"),
	}},
	{FlashcardsFile, "Các danh sách từ đã giao cho lớp để luyện thẻ ghi nhớ.", "The word lists given to classes for flashcard practice.", []Column{
		col("id", "Mã lần giao", "ID of the assignment of the list"),
		col("word_list_id", "Mã danh sách từ (word_lists.csv)", "Word list ID (word_lists.csv)"),
		col("class_id", "Mã lớp (classes.csv)", "Class ID (classes.csv)"),
		col("new_words_per_day", "Số từ mới mỗi ngày", "New words a day"),
		col("daily_reminder", "Có nhắc luyện tập hằng ngày", "Whether students are reminded each day"),
		col("assigned_by", "Mã tài khoản đã giao (users.csv)", "ID of the account that assigned it (users.csv)"),
		col("assigned_at", "Lúc giao", "When it was assigned"),
	}},
	{WordReviewsFile, "Mức ghi nhớ của từng học viên với từng từ đã ôn.", "How well each student knows each word they have reviewed.", []Column{
		col("student_id", "Mã tài khoản của học viên (users.csv)", "Account ID of the student (users.csv)"),
		col("word_id", "Mã từ (words.csv)", "Word ID (words.csv)"),
		col("ease", "Độ dễ, từ 1.30 đến 3.00", "Ease, from 1.30 to 3.00"),
		col("interval_days", "Khoảng cách tới lần ôn sau, tính bằng ngày", "Days to the next review"),
		col("repetitions", "Số lần nhớ liên tiếp", "Times remembered in a row"),
		col("lapses", "Số lần quên", "Times forgotten"),
		col("due_at", "Lúc cần ôn lại", "When the next review is due"),
		col("last_grade", "Tự đánh giá gần nhất, từ 1 (chưa nhớ) đến 4 (dễ)", "Latest self-rating, from 1 (again) to 4 (easy)"),
		col("first_reviewed_at", "Lần ôn đầu tiên", "First review"),
		col("last_reviewed_at", "Lần ôn gần nhất", "Latest review"),
	}},
	{PracticeDaysFile, "Số lượt ôn từ của mỗi học viên trong mỗi ngày có luyện tập.", "How many reviews each student did on each day they practised.", []Column{
		col("student_id", "Mã tài khoản của học viên (users.csv)", "Account ID of the student (users.csv)"),
		col("day", "Ngày theo giờ Việt Nam, dạng YYYY-MM-DD", "Day in Vietnam time, as YYYY-MM-DD"),
		col("reviews", "Số lượt ôn", "Number of reviews"),
	}},
	{CoursesFile, "Các khoá học của giáo viên.", "The teachers' courses.", []Column{
		col("id", "Mã khoá học", "Course ID"),
		col("title", "Tên khoá học", "Course title"),
		col("level", "Trình độ, nếu có", "Level, if any"),
		col("description", "Mô tả, nếu có", "Description, if any"),
		col("status", "Trạng thái (draft hoặc published)", "Status (draft or published)"),
		col("owner_id", "Mã tài khoản sở hữu (users.csv)", "ID of the account that owns it (users.csv)"),
		col("created_by", "Mã tài khoản đã tạo (users.csv)", "ID of the account that created it (users.csv)"),
		col("created_at", "Lúc tạo", "When it was created"),
		col("updated_at", "Lần sửa gần nhất", "Latest change"),
		col("deleted_at", "Lúc xoá; trống nếu chưa xoá", "When it was deleted; empty if it was not"),
	}},
	{CourseUnitsFile, "Các chương của mỗi khoá học, theo thứ tự.", "The units of each course, in order.", []Column{
		col("id", "Mã chương", "Unit ID"),
		col("course_id", "Mã khoá học (courses.csv)", "Course ID (courses.csv)"),
		col("position", "Vị trí trong khoá học, bắt đầu từ 0", "Place in the course, from 0"),
		col("title", "Tên chương", "Unit title"),
		col("release_rule", "Khi nào chương mở (open, after_previous hoặc on_date)", "When the unit opens (open, after_previous or on_date)"),
		col("release_on", "Ngày mở, dạng YYYY-MM-DD, nếu mở theo ngày", "Day it opens, as YYYY-MM-DD, if it opens on a date"),
		col("created_at", "Lúc tạo", "When it was created"),
		col("updated_at", "Lần sửa gần nhất", "Latest change"),
	}},
	{CourseLessonsFile, "Các bài học của mỗi chương, theo thứ tự.", "The lessons of each unit, in order.", []Column{
		col("id", "Mã bài học", "Lesson ID"),
		col("course_unit_id", "Mã chương (course_units.csv)", "Unit ID (course_units.csv)"),
		col("position", "Vị trí trong chương, bắt đầu từ 0", "Place in the unit, from 0"),
		col("kind", "Loại (reading, video, listening, flashcards hoặc test)", "Kind (reading, video, listening, flashcards or test)"),
		col("title", "Tên bài học", "Lesson title"),
		col("status", "Trạng thái (draft hoặc published)", "Status (draft or published)"),
		col("published_at", "Lúc phát hành; trống nếu là bản nháp", "When it was published; empty for a draft"),
		col("minutes", "Thời lượng do giáo viên đặt, tính bằng phút, nếu có", "Minutes the teacher set, if any"),
		col("body", "Nội dung bài học, dạng JSON, nếu có", "The lesson's text, as JSON, if any"),
		col("word_list_id", "Mã danh sách từ của bài thẻ ghi nhớ (word_lists.csv)", "ID of a flashcard lesson's word list (word_lists.csv)"),
		col("test_id", "Mã đề của bài kiểm tra (tests.csv)", "ID of a test lesson's test (tests.csv)"),
		col("created_at", "Lúc tạo", "When it was created"),
		col("updated_at", "Lần sửa gần nhất", "Latest change"),
	}},
	{CourseClassesFile, "Các khoá học đã giao cho lớp.", "The courses given to classes.", []Column{
		col("course_id", "Mã khoá học (courses.csv)", "Course ID (courses.csv)"),
		col("class_id", "Mã lớp (classes.csv)", "Class ID (classes.csv)"),
		col("starts_on", "Ngày bắt đầu, dạng YYYY-MM-DD", "Day it starts, as YYYY-MM-DD"),
		col("pace", "Nhịp học (self_paced hoặc unit_per_week)", "Pace (self_paced or unit_per_week)"),
		col("assigned_by", "Mã tài khoản đã giao (users.csv)", "ID of the account that assigned it (users.csv)"),
		col("assigned_at", "Lúc giao", "When it was assigned"),
	}},
	{LessonProgressFile, "Các bài học mỗi học viên đã hoàn thành.", "The lessons each student has finished.", []Column{
		col("course_lesson_id", "Mã bài học (course_lessons.csv)", "Lesson ID (course_lessons.csv)"),
		col("student_id", "Mã tài khoản của học viên (users.csv)", "Account ID of the student (users.csv)"),
		col("completed_at", "Lúc hoàn thành", "When it was finished"),
	}},
}

var answersFile = File{AnswersFile, "Mọi câu trả lời của mọi lượt làm bài. Chỉ có khi bạn chọn kèm câu trả lời.",
	"Every answer of every attempt. It is present only when you chose to include answers.", []Column{
		col("attempt_id", "Mã lượt làm bài (attempts.csv)", "Attempt ID (attempts.csv)"),
		col("question_id", "Mã câu hỏi trong phiên bản", "ID of the question in the version"),
		col("answer", "Câu trả lời của học viên, dạng JSON", "The student's answer, as JSON"),
		col("removed", "true nếu câu trả lời đã bị xoá theo thời hạn lưu giữ; điểm vẫn còn", "true if the answer was removed after its retention period; the scores stay"),
		col("requires_manual", "Cần giáo viên chấm tay", "Needs the teacher to grade it"),
		col("auto_score", "Điểm tự động", "Automatic score"),
		col("manual_score", "Điểm giáo viên chấm", "Teacher's score"),
		col("final_score", "Điểm cuối cùng (điểm giáo viên nếu có, nếu không là điểm tự động)", "Final score (the teacher's if there is one, else the automatic one)"),
		col("band", "Band của bài luận đã chấm, từ 3 đến 9; trống với các dạng câu khác", "The band of a graded essay, 3 to 9; empty for other types"),
		col("criteria", "Band của từng tiêu chí chấm, dạng mã tiêu chí=band, cách nhau bằng dấu chấm phẩy", "The band of each rubric criterion, as criterion ID=band, separated by semicolons"),
		col("grader_comment", "Nhận xét khi chấm, nếu có", "Grader's comment, if any"),
		col("graded_by", "Mã tài khoản đã chấm", "ID of the account that graded it"),
		col("graded_at", "Lúc chấm", "When it was graded"),
		col("updated_at", "Lần lưu gần nhất", "Latest save"),
	}}

var lateAnswersFile = File{LateAnswersFile, "Các câu trả lời đến sau khi hết giờ làm bài. Chúng không được tính điểm, trừ khi giáo viên đã chấp nhận. Chỉ có khi bạn chọn kèm câu trả lời.",
	"The answers that arrived after the time ran out. None counts unless a teacher accepted it. It is present only when you chose to include answers.", []Column{
		col("attempt_id", "Mã lượt làm bài (attempts.csv)", "Attempt ID (attempts.csv)"),
		col("question_id", "Mã câu hỏi trong phiên bản", "ID of the question in the version"),
		col("answer", "Câu trả lời của học viên, dạng JSON", "The student's answer, as JSON"),
		col("removed", "true nếu câu trả lời đã bị xoá theo thời hạn lưu giữ", "true if the answer was removed after its retention period"),
		col("typed_at", "Lúc học viên gõ, theo đồng hồ của thiết bị; hệ thống không kiểm chứng được", "When the student typed it, by the device's clock; the server could not check it"),
		col("received_at", "Lúc máy chủ nhận được", "When the server received it"),
		col("last_heard_at", "Lần cuối máy chủ nhận tín hiệu từ bài làm trước khi hết giờ", "The last time the server heard from the paper before the time ran out"),
		col("result_released", "true nếu khi đó học viên đã xem được điểm từng câu, đáp án, lời giải hoặc lời thoại", "true if the student could already read the score of each question, the correct answers, the explanations or a transcript by then"),
		col("accepted_at", "Lúc giáo viên chấp nhận tính câu này; trống nếu chưa", "When a teacher let it count; empty if none did"),
		col("accepted_by", "Mã tài khoản đã chấp nhận (users.csv)", "ID of the account that accepted it (users.csv)"),
		col("replaced_answer", "Câu trả lời đúng giờ mà câu này thay thế khi được chấp nhận, dạng JSON; trống nếu chưa chấp nhận, nếu trước đó câu bị bỏ trống, hoặc nếu đã bị xoá theo thời hạn lưu giữ", "The answer given in time that this one replaced when it was accepted, as JSON; empty if it was not accepted, if the question had been left blank, or once removed after its retention period"),
	}}

// Files lists the CSV files of an export in the order the ZIP holds them:
// late_answers.csv and answers.csv close the list, and only when includeAnswers
// is true.
func Files(includeAnswers bool) []File {
	out := make([]File, len(catalogue), len(catalogue)+2)
	copy(out, catalogue)
	if includeAnswers {
		out = append(out, lateAnswersFile, answersFile)
	}
	return out
}

// Readme words the README.txt of a ZIP of files: Vietnamese first, then
// English, each saying what the ZIP is, how its files are written and what
// every column of every file holds.
func Readme(files []File) string {
	var b strings.Builder
	for i, lang := range []struct {
		intro    []string
		describe func(File) string
		column   func(Column) string
	}{
		{viIntro, func(f File) string { return f.VI }, func(c Column) string { return c.VI }},
		{enIntro, func(f File) string { return f.EN }, func(c Column) string { return c.EN }},
	} {
		if i > 0 {
			b.WriteString("\r\n==========\r\n\r\n")
		}
		for _, line := range lang.intro {
			b.WriteString(line + "\r\n")
		}
		for _, f := range files {
			b.WriteString("\r\n" + f.Name + "\r\n")
			b.WriteString(lang.describe(f) + "\r\n")
			for _, c := range f.Columns {
				b.WriteString("  " + c.Name + ": " + lang.column(c) + "\r\n")
			}
		}
	}
	return b.String()
}

var viIntro = []string{
	"BẢN XUẤT DỮ LIỆU QUIZZIVY",
	"",
	"Tệp ZIP này gồm các tệp CSV, mỗi tệp một loại dữ liệu. Mọi tệp đều mã hoá UTF-8 và mở được bằng Excel hoặc Google Trang tính.",
	"Mọi thời điểm theo giờ UTC, dạng ISO 8601 (ví dụ 2026-10-14T09:30:00Z). Ô trống nghĩa là không có giá trị.",
	"Giá trị đúng sai viết là true hoặc false. Giá trị bắt đầu bằng = + - hoặc @ được thêm dấu nháy đơn ở đầu để bảng tính không chạy nó như công thức.",
	"Các cột có đuôi _id nối các tệp với nhau: cột id của tệp này là cột _id của tệp kia.",
	"Tệp này chứa dữ liệu cá nhân. Hãy lưu ở nơi an toàn và xoá khi không còn cần.",
}

var enIntro = []string{
	"QUIZZIVY DATA EXPORT",
	"",
	"This ZIP holds CSV files, one for each kind of data. Every file is UTF-8 and opens in Excel or Google Sheets.",
	"Every time is in UTC, written in ISO 8601 (for example 2026-10-14T09:30:00Z). An empty cell means there is no value.",
	"Yes/no values are written true or false. A value that begins with = + - or @ has a single quote put before it, so a spreadsheet does not run it as a formula.",
	"Columns ending in _id join the files: a file's id column is another file's _id column.",
	"This ZIP holds personal data. Keep it somewhere safe and delete it when you no longer need it.",
}
