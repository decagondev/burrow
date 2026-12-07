// SwingCheck.java - Swing on Burrow's X desktop (W45-S07, make
// java-swing-smoke): one window, which dwm tiles to the whole screen below
// its bar: a text field at the top, a large panel in the middle whose
// colour shows the state, and a large button at the bottom. Its colours are
// what the smoke's pixel checks wait for: blue at the start, orange once
// the field has taken "burrow" and Enter, green once the button is
// clicked. Each step is printed too ("swing: ..."), and "swing: closed"
// when the window goes. Draws only in its own window.
// Docs: docs/04-plan/waves/WAVE-45-java.md (S07).
import java.awt.BorderLayout;
import java.awt.Color;
import java.awt.Dimension;
import java.awt.Font;
import java.awt.event.WindowAdapter;
import java.awt.event.WindowEvent;
import javax.swing.JButton;
import javax.swing.JFrame;
import javax.swing.JLabel;
import javax.swing.JPanel;
import javax.swing.JTextField;
import javax.swing.SwingConstants;
import javax.swing.SwingUtilities;

public class SwingCheck {
    static final Color START = new Color(0x2a6fdb);
    static final Color TYPED = new Color(0xe8a33d);
    static final Color CLICKED = new Color(0x3cb371);

    public static void main(String[] args) {
        SwingUtilities.invokeLater(() -> {
            JFrame f = new JFrame("swingcheck");
            JPanel state = new JPanel(new BorderLayout());
            state.setBackground(START);
            JLabel label = new JLabel("Swing on Burrow", SwingConstants.CENTER);
            label.setFont(new Font(Font.SANS_SERIF, Font.BOLD, 28));
            label.setForeground(Color.WHITE);
            state.add(label, BorderLayout.NORTH);
            JTextField field = new JTextField();
            field.setFont(new Font(Font.SANS_SERIF, Font.PLAIN, 20));
            field.addActionListener(e -> {
                System.out.println("swing: typed " + field.getText());
                state.setBackground(TYPED);
            });
            JButton button = new JButton("Click");
            button.setPreferredSize(new Dimension(200, 200));
            button.addActionListener(e -> {
                System.out.println("swing: clicked");
                state.setBackground(CLICKED);
            });
            f.add(field, BorderLayout.NORTH);
            f.add(state, BorderLayout.CENTER);
            f.add(button, BorderLayout.SOUTH);
            f.addWindowListener(new WindowAdapter() {
                @Override public void windowClosed(WindowEvent e) {
                    System.out.println("swing: closed");
                    System.exit(0);
                }
            });
            f.setDefaultCloseOperation(JFrame.DISPOSE_ON_CLOSE);
            f.setSize(800, 600);
            f.setVisible(true);
            field.requestFocusInWindow();
            System.out.println("swing: shown");
        });
    }
}
