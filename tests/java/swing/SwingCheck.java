// SwingCheck.java - a Swing window for make java-swing-smoke (W45-S08):
// a frame "swingcheck" whose panel (#2060a0) holds a text field and a
// button "Go". When dwm has tiled the frame it prints where the field and
// the button are on the screen and "swing: shown"; a click on the button prints
// "swing: clicked <the field's text>" and turns the panel #20a060; when the
// field holds "burrow" it prints "swing: typed burrow" and turns the panel
// #a06020, so the smoke can wait for typed text and a tablet click by pixel. Closing the
// window prints "swing: closed" and exits 0. Prints to stdout only.
// Docs: docs/04-plan/waves/WAVE-45-java.md (S08).
import java.awt.Color;
import java.awt.Point;
import java.awt.event.ComponentAdapter;
import java.awt.event.ComponentEvent;
import java.awt.event.WindowAdapter;
import java.awt.event.WindowEvent;
import javax.swing.JButton;
import javax.swing.JComponent;
import javax.swing.JFrame;
import javax.swing.JPanel;
import javax.swing.JTextField;
import javax.swing.SwingUtilities;
import javax.swing.event.DocumentEvent;
import javax.swing.event.DocumentListener;

public class SwingCheck {
    static void at(String what, JComponent c) {
        Point p = c.getLocationOnScreen();
        System.out.printf("swing: %s at %d %d%n", what, p.x + c.getWidth() / 2, p.y + c.getHeight() / 2);
    }

    public static void main(String[] args) {
        SwingUtilities.invokeLater(() -> {
            JFrame f = new JFrame("swingcheck");
            JPanel p = new JPanel();
            p.setBackground(new Color(0x2060a0));
            JTextField field = new JTextField(16);
            JButton go = new JButton("Go");
            go.addActionListener(e -> {
                System.out.println("swing: clicked " + field.getText());
                p.setBackground(new Color(0x20a060));
            });
            field.getDocument().addDocumentListener(new DocumentListener() {
                void changed() {
                    if (field.getText().equals("burrow")) {
                        System.out.println("swing: typed burrow");
                        p.setBackground(new Color(0xa06020));
                    }
                }

                public void insertUpdate(DocumentEvent e) { changed(); }
                public void removeUpdate(DocumentEvent e) { changed(); }
                public void changedUpdate(DocumentEvent e) { changed(); }
            });
            p.add(field);
            p.add(go);
            f.setContentPane(p);
            f.setDefaultCloseOperation(JFrame.DO_NOTHING_ON_CLOSE);
            f.addWindowListener(new WindowAdapter() {
                @Override
                public void windowOpened(WindowEvent e) {
                    field.requestFocusInWindow();
                }

                @Override
                public void windowClosing(WindowEvent e) {
                    System.out.println("swing: closed");
                    System.exit(0);
                }
            });
            // dwm tiles the window to the screen: where the field and the
            // button are is known once the panel has that size.
            p.addComponentListener(new ComponentAdapter() {
                boolean said;

                @Override
                public void componentResized(ComponentEvent e) {
                    if (said || p.getWidth() <= 640) return;
                    said = true;
                    SwingUtilities.invokeLater(() -> {
                        at("field", field);
                        at("button", go);
                        System.out.println("swing: shown");
                    });
                }
            });
            f.setSize(640, 400);
            f.setVisible(true);
        });
    }
}
